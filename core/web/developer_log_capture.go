package web

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"
)

const developerLogLimit = 16 << 10

type developerLogEntry struct {
	Time     string `json:"time"`
	AppID    string `json:"app_id"`
	AppName  string `json:"app_name"`
	IP       string `json:"ip"`
	Method   string `json:"method"`
	Path     string `json:"path"`
	Query    string `json:"query,omitempty"`
	Request  string `json:"request,omitempty"`
	Status   int    `json:"status"`
	Response string `json:"response,omitempty"`
}

type developerLogKey struct{}

func setDeveloperLogSubject(r *http.Request, subject *developerSubject) {
	entry, ok := r.Context().Value(developerLogKey{}).(*developerLogEntry)
	if !ok || subject == nil {
		return
	}
	if subject.app != nil {
		entry.AppID, entry.AppName = subject.app.ID, subject.app.Name
	} else if subject.admin {
		entry.AppID, entry.AppName = "admin", "管理员 MCP"
	}
}

type developerLogBuffer []byte

func (buffer *developerLogBuffer) Write(data []byte) (int, error) {
	remaining := developerLogLimit + 1 - len(*buffer)
	*buffer = append(*buffer, data[:min(remaining, len(data))]...)
	return len(data), nil
}

type developerLogBody struct {
	io.Reader
	io.Closer
}

type developerLogWriter struct {
	developerAuditWriter
	body developerLogBuffer
}

func (writer *developerLogWriter) Write(data []byte) (int, error) {
	count, err := writer.developerAuditWriter.Write(data)
	if writer.status >= 400 || strings.Contains(writer.Header().Get("Content-Type"), "json") {
		writer.body.Write(data[:count])
	}
	return count, err
}

func (writer *developerLogWriter) Unwrap() http.ResponseWriter { return writer.ResponseWriter }

func (writer *developerLogWriter) Flush() {
	if writer.status == 0 {
		writer.WriteHeader(http.StatusOK)
	}
	_ = http.NewResponseController(writer.ResponseWriter).Flush()
}

func (s *Server) withDeveloperLog(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if s.developerLogs == nil {
			next.ServeHTTP(w, r)
			return
		}
		entry := &developerLogEntry{
			Time: time.Now().Format("2006-01-02 15:04:05.000"), AppID: "unknown", AppName: "未识别应用",
			Method: r.Method, IP: s.resolveOpenAPIClientIP(r).String(),
		}
		if len(r.URL.Path) > developerLogLimit {
			entry.Path = "[路径过长，已省略]"
		} else {
			entry.Path = strings.Clone(r.URL.EscapedPath())
		}
		r = r.WithContext(context.WithValue(r.Context(), developerLogKey{}, entry))
		var body developerLogBuffer
		media := strings.ToLower(strings.TrimSpace(strings.SplitN(r.Header.Get("Content-Type"), ";", 2)[0]))
		if r.Body != nil && r.Body != http.NoBody {
			switch {
			case r.URL.Path == "/api/v1/open-api/token":
				entry.Request = "[应用凭据已隐藏]"
			case media == "" || media == "application/json" || strings.HasSuffix(media, "+json") || media == "application/x-www-form-urlencoded" || media == "text/plain":
				r.Body = developerLogBody{io.TeeReader(r.Body, &body), r.Body}
			default:
				entry.Request = "[文件或非结构化内容已省略]"
			}
		}
		writer := &developerLogWriter{developerAuditWriter: developerAuditWriter{ResponseWriter: w}}
		next.ServeHTTP(writer, r)
		entry.Status = writer.status
		if entry.Status == 0 {
			entry.Status = http.StatusOK
		}
		var query string
		if len(r.URL.RawQuery) > developerLogLimit {
			entry.Query = "[查询参数过长，已省略]"
		} else {
			query = strings.Clone(r.URL.RawQuery)
		}
		if len(body) == 0 && r.ContentLength > 0 && entry.Request == "" {
			entry.Request = "[处理程序未读取请求体]"
		}
		response := writer.body
		if entry.Path == "/api/v1/open-api/token" && entry.Status < 400 {
			response = nil
		}
		s.developerLogs.record(func() developerLogEntry {
			if query != "" {
				entry.Query = developerLogForm(query)
			}
			if len(body) > developerLogLimit {
				entry.Request = "[请求体超过 16 KiB，已省略]"
			} else if len(body) > 0 {
				if media == "application/x-www-form-urlencoded" {
					entry.Request = developerLogForm(string(body))
				} else if media == "text/plain" && !json.Valid(body) {
					entry.Request = developerLogText(body)
				} else {
					entry.Request = developerLogJSON(body)
				}
			}
			entry.Response = developerLogError(entry.Status, response)
			return *entry
		})
	})
}

var developerSensitiveField = regexp.MustCompile(`(?i)pass(word|wd)?|pwd|secret|token|authorization|cookie|credential|signature|api[_-]?key|app[_-]?key|private[_-]?key|access[_-]?key|raw_body_base64|^key$|^value$|^headers$|^env$|^code$|^source$|^script$|^content$|^config$|^data$|密码|密钥`)
var developerSensitiveText = regexp.MustCompile(`(?i)\b(bearer|basic)\s+\S+|(?:password|passwd|pwd|secret|token|authorization|cookie|credential|signature|key|密码|密钥)["'\s]*[:=]`)

func developerLogText(data []byte) string {
	if developerSensitiveText.Match(data) || bytes.ContainsAny(data, "{<\x00") {
		return "[敏感或非文本内容已省略]"
	}
	return strings.TrimSpace(string(data))
}

func developerLogForm(raw string) string {
	values, err := url.ParseQuery(strings.TrimPrefix(raw, "?"))
	if err != nil {
		return "[参数格式无效]"
	}
	for key, items := range values {
		if developerSensitiveField.MatchString(key) {
			values.Set(key, "***")
			continue
		}
		for index, item := range items {
			if developerSensitiveText.MatchString(item) {
				items[index] = "***"
			}
		}
	}
	return values.Encode()
}

func redactDeveloperLog(value any) any {
	switch typed := value.(type) {
	case map[string]any:
		for key, child := range typed {
			if _, numeric := child.(json.Number); key == "code" && numeric {
				continue
			}
			if text, ok := child.(string); ok && key == "query" {
				typed[key] = developerLogForm(text)
			} else if developerSensitiveField.MatchString(key) && child != nil {
				typed[key] = "***"
			} else {
				typed[key] = redactDeveloperLog(child)
			}
		}
	case []any:
		for index, child := range typed {
			typed[index] = redactDeveloperLog(child)
		}
	case string:
		if developerSensitiveText.MatchString(typed) {
			return "***"
		}
	}
	return value
}

func developerLogJSON(raw []byte) string {
	var value any
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	if !json.Valid(raw) || decoder.Decode(&value) != nil {
		return "[非 JSON 内容已省略]"
	}
	data, _ := json.Marshal(redactDeveloperLog(value))
	return string(data)
}

func developerLogError(status int, body []byte) string {
	if status < 400 && len(body) == 0 {
		return ""
	}
	var envelope struct {
		Code   int             `json:"code"`
		Error  json.RawMessage `json:"error"`
		OK     *bool           `json:"success"`
		Result struct {
			IsError bool `json:"isError"`
			Content []struct {
				Text string `json:"text"`
			} `json:"content"`
		} `json:"result"`
	}
	parsed := len(body) <= developerLogLimit && json.Unmarshal(body, &envelope) == nil
	if status < 400 {
		hasError := len(envelope.Error) > 0 && string(envelope.Error) != "null" && string(envelope.Error) != `""` && string(envelope.Error) != "false"
		failed := envelope.Result.IsError || hasError || envelope.OK != nil && !*envelope.OK || envelope.Code != 0 && envelope.Code != 200
		if !parsed || !failed {
			return ""
		}
	}
	if len(body) > developerLogLimit {
		return "[异常响应超过 16 KiB，已省略]"
	}
	if parsed && envelope.Result.IsError && len(envelope.Result.Content) > 0 {
		body = []byte(envelope.Result.Content[0].Text)
	}
	if json.Valid(body) {
		return developerLogJSON(body)
	}
	if len(body) == 0 {
		return "[无响应正文]"
	}
	return developerLogText(body)
}
