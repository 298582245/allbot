package web

import (
	"crypto/subtle"
	"database/sql"
	"encoding/json"
	"fmt"
	"html/template"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/allbot/allbot/core/config"
	"github.com/allbot/allbot/core/payment"
	qrcode "github.com/skip2/go-qrcode"
)

func (s *Server) handlePaymentSettings(w http.ResponseWriter, r *http.Request) {
	db := s.adapterManager.GetDatabase()
	switch r.Method {
	case http.MethodGet:
		settings, err := db.GetPaymentSettings()
		if err != nil {
			s.jsonError(w, "获取支付设置失败: "+err.Error(), http.StatusInternalServerError)
			return
		}
		s.jsonResponse(w, publicPaymentSettings(settings))
	case http.MethodPut:
		var settings config.PaymentSettings
		if err := json.NewDecoder(r.Body).Decode(&settings); err != nil {
			s.jsonError(w, "请求数据无效", http.StatusBadRequest)
			return
		}
		if err := db.SavePaymentSettings(&settings); err != nil {
			s.jsonError(w, "保存支付设置失败: "+err.Error(), http.StatusBadRequest)
			return
		}
		saved, err := db.GetPaymentSettings()
		if err != nil {
			s.jsonError(w, "读取支付设置失败: "+err.Error(), http.StatusInternalServerError)
			return
		}
		s.jsonResponse(w, publicPaymentSettings(saved))
	default:
		s.jsonError(w, "Method not allowed", http.StatusMethodNotAllowed)
	}
}

func (s *Server) handlePaymentOrders(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		s.jsonError(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	query := r.URL.Query()
	orders, total, err := s.adapterManager.GetDatabase().ListPaymentOrders(config.PaymentOrderQuery{
		OrderNo:  strings.TrimSpace(query.Get("order_no")),
		UnionID:  strings.TrimSpace(query.Get("union_id")),
		PluginID: strings.TrimSpace(query.Get("plugin_id")),
		Provider: strings.TrimSpace(query.Get("provider")),
		Method:   strings.TrimSpace(query.Get("method")),
		Status:   strings.TrimSpace(query.Get("status")),
		Limit:    intQueryValue(query.Get("limit"), 20),
		Offset:   intQueryValue(query.Get("offset"), 0),
	})
	if err != nil {
		s.jsonError(w, "获取支付订单失败: "+err.Error(), http.StatusInternalServerError)
		return
	}
	s.jsonResponse(w, map[string]interface{}{"items": orders, "total": total})
}

func (s *Server) handlePaymentOrderDetail(w http.ResponseWriter, r *http.Request) {
	path := strings.TrimPrefix(r.URL.Path, "/api/payments/orders/")
	path = strings.Trim(path, "/")
	if strings.HasSuffix(path, "/query") {
		s.handlePaymentOrderQuery(w, r)
		return
	}
	orderNo := strings.TrimSpace(path)
	if orderNo == "" || strings.Contains(orderNo, "/") {
		s.jsonError(w, "订单号不能为空", http.StatusBadRequest)
		return
	}
	switch r.Method {
	case http.MethodGet:
		s.writePaymentOrderDetail(w, orderNo)
	case http.MethodDelete:
		s.deletePaymentOrder(w, orderNo)
	default:
		s.jsonError(w, "Method not allowed", http.StatusMethodNotAllowed)
	}
}

func (s *Server) writePaymentOrderDetail(w http.ResponseWriter, orderNo string) {
	db := s.adapterManager.GetDatabase()
	order, err := db.GetPaymentOrder(orderNo)
	if err == sql.ErrNoRows {
		s.jsonError(w, "订单不存在", http.StatusNotFound)
		return
	}
	if err != nil {
		s.jsonError(w, "获取支付订单失败: "+err.Error(), http.StatusInternalServerError)
		return
	}
	events, err := db.ListPaymentEvents(orderNo)
	if err != nil {
		s.jsonError(w, "获取支付事件失败: "+err.Error(), http.StatusInternalServerError)
		return
	}
	s.jsonResponse(w, map[string]interface{}{"order": order, "events": events})
}

func (s *Server) deletePaymentOrder(w http.ResponseWriter, orderNo string) {
	err := s.adapterManager.GetDatabase().DeletePaymentOrder(orderNo)
	if err == sql.ErrNoRows {
		s.jsonError(w, "订单不存在", http.StatusNotFound)
		return
	}
	if err != nil {
		s.jsonError(w, "删除支付订单失败: "+err.Error(), http.StatusInternalServerError)
		return
	}
	s.jsonResponse(w, map[string]string{"message": "支付订单已删除"})
}

func (s *Server) handlePaymentNotifyEpay(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodPost {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	ok := s.confirmEpayRequest(r, true)
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	if ok {
		_, _ = w.Write([]byte("success"))
		return
	}
	_, _ = w.Write([]byte("fail"))
}

func (s *Server) handlePaymentReturnEpay(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodPost {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	ok := s.confirmEpayRequest(r, false)
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	_ = paymentReturnTemplate.Execute(w, ok)
}

const paymentPageStyles = `<style>
* { box-sizing: border-box; }
body { margin: 0; min-height: 100vh; display: grid; place-items: center; padding: 24px 16px; background: #f8fafc; color: #1e293b; font: 1rem/1.6 Inter, "PingFang SC", "Microsoft YaHei", system-ui, sans-serif; }
main { width: 100%; max-width: 28rem; padding: 1.5rem; border: 1px solid #e2e8f0; border-radius: 12px; background: #fff; overflow-wrap: anywhere; }
h1 { margin: 0 0 .5rem; font-size: 1.5rem; line-height: 1.4; }
p { margin: 0; color: #475569; }
.success { color: #15803d; }
.pending { color: #92400e; }
.error { color: #b91c1c; }
.next { margin-top: 1.5rem; padding-top: 1rem; border-top: 1px solid #e2e8f0; }
.next h2 { margin: 0 0 .25rem; font-size: 1rem; }
</style>`

var paymentReturnTemplate = template.Must(template.New("payment-return").Parse(`<!doctype html>
<html lang="zh-CN">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>支付结果</title>
` + paymentPageStyles + `
</head>
<body>
<main>
  {{if .}}
  <h1 class="success">支付成功</h1>
  <p>付款结果已通过验证。</p>
  {{else}}
  <h1 class="pending">支付结果待确认</h1>
  <p>目前还无法确认这笔付款。</p>
  {{end}}
  <section class="next">
    <h2>下一步</h2>
    {{if .}}
    <p>请返回聊天窗口，查看订单处理结果。</p>
    {{else}}
    <p>请返回聊天窗口，稍后查看支付状态。如果已经付款，请等待确认，避免重复支付。</p>
    {{end}}
  </section>
</main>
</body>
</html>`))

func (s *Server) handleOpenAPIQRCode(w http.ResponseWriter, r *http.Request) {
	content := strings.TrimSpace(r.URL.Query().Get("text"))
	if content == "" {
		content = strings.TrimSpace(r.URL.Query().Get("content"))
	}
	if content == "" {
		s.rawJSONError(w, "二维码内容不能为空", http.StatusBadRequest)
		return
	}
	if len(content) > 2048 {
		s.rawJSONError(w, "二维码内容不能超过 2048 字符", http.StatusBadRequest)
		return
	}
	s.writeQRCodePNG(w, content)
}

func (s *Server) handlePaymentQRCode(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	path := strings.Trim(strings.TrimPrefix(r.URL.Path, "/api/open/payments/qrcode/"), "/")
	parts := strings.Split(path, "/")
	if len(parts) != 2 || !strings.HasSuffix(parts[1], ".png") {
		s.rawJSONError(w, "二维码路径无效", http.StatusBadRequest)
		return
	}
	orderNo := strings.TrimSpace(parts[0])
	token := strings.TrimSuffix(strings.TrimSpace(parts[1]), ".png")
	if orderNo == "" || token == "" {
		s.rawJSONError(w, "二维码路径无效", http.StatusBadRequest)
		return
	}
	order, err := s.adapterManager.GetDatabase().GetPaymentOrder(orderNo)
	if err == sql.ErrNoRows {
		s.rawJSONError(w, "订单不存在", http.StatusNotFound)
		return
	}
	if err != nil {
		s.rawJSONError(w, "获取支付订单失败: "+err.Error(), http.StatusInternalServerError)
		return
	}
	content := payment.PaymentQRCodeContent(order)
	if content == "" {
		s.rawJSONError(w, "订单缺少二维码内容", http.StatusBadRequest)
		return
	}
	if token != payment.PaymentQRCodeToken(order.OrderNo, content) {
		s.rawJSONError(w, "二维码 token 无效", http.StatusForbidden)
		return
	}
	s.writeQRCodePNG(w, content)
}

func (s *Server) writeQRCodePNG(w http.ResponseWriter, content string) {
	png, err := qrcode.Encode(content, qrcode.Medium, 256)
	if err != nil {
		s.rawJSONError(w, "生成二维码失败: "+err.Error(), http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "image/png")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write(png)
}

func (s *Server) handleAlipayBillCashier(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	cashierToken := strings.TrimSpace(r.URL.Query().Get("token"))
	if cashierToken == "" {
		s.rawJSONError(w, "cashier access token is invalid", http.StatusNotFound)
		return
	}
	orderNo := strings.Trim(strings.TrimPrefix(r.URL.Path, "/api/open/payments/alipay-bill/cashier/"), "/")
	if orderNo == "" || strings.Contains(orderNo, "/") {
		s.rawJSONError(w, "订单号不能为空", http.StatusBadRequest)
		return
	}
	db := s.adapterManager.GetDatabase()
	order, err := db.GetPaymentOrder(orderNo)
	if err == sql.ErrNoRows {
		s.rawJSONError(w, "cashier access token is invalid", http.StatusNotFound)
		return
	}
	if err == nil && subtle.ConstantTimeCompare([]byte(cashierToken), []byte(order.CashierToken)) != 1 {
		s.rawJSONError(w, "cashier access token is invalid", http.StatusNotFound)
		return
	}
	if err != nil {
		s.rawJSONError(w, "获取支付订单失败: "+err.Error(), http.StatusInternalServerError)
		return
	}
	settings, err := db.GetPaymentSettings()
	if err != nil {
		s.rawJSONError(w, "获取支付设置失败: "+err.Error(), http.StatusInternalServerError)
		return
	}
	if !strings.EqualFold(order.Provider, "alipay_bill") || order.Status != "pending" {
		s.rawJSONError(w, "订单不可支付", http.StatusBadRequest)
		return
	}
	userID := strings.TrimSpace(settings.AlipayBill.TransferUserID)
	if userID == "" {
		s.rawJSONError(w, "支付宝收款 UID 未配置", http.StatusBadRequest)
		return
	}
	data := struct {
		UserID string
		Amount string
		Remark string
	}{UserID: userID, Amount: fmt.Sprintf("%d.%02d", order.AmountCents/100, order.AmountCents%100), Remark: "订单:" + order.OrderNo}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	_ = alipayBillCashierTemplate.Execute(w, data)
}

var alipayBillCashierTemplate = template.Must(template.New("alipay-bill-cashier").Parse(`<!doctype html>
<html lang="zh-CN">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>支付宝付款</title>
` + paymentPageStyles + `
<script async src="https://gw.alipayobjects.com/as/g/h5-lib/alipayjsapi/3.1.1/alipayjsapi.min.js"></script>
</head>
<body>
<main>
  <div id="cashier-status" role="status" aria-live="polite" aria-atomic="true" hidden>
    <h1 id="status">正在打开支付宝付款</h1>
    <p id="description">请稍候。</p>
    <section class="next">
      <h2>下一步</h2>
      <p id="next-step">请在支付宝内完成付款，再返回聊天窗口查看状态。</p>
    </section>
  </div>
  <noscript><p>需要启用 JavaScript 才能打开付款页面。请使用支付宝重新打开原付款链接。</p></noscript>
</main>
<script>
(function(){
  var userId = {{.UserID}};
  var money = {{.Amount}};
  var remark = {{.Remark}};
  document.getElementById('cashier-status').hidden = false;
  var status = document.getElementById('status');
  var description = document.getElementById('description');
  var nextStep = document.getElementById('next-step');
  var launched = false;
  var timer;

  function showFailure(message){
    clearTimeout(timer);
    document.removeEventListener('AlipayJSBridgeReady', openPayment, false);
    launched = false;
    status.className = 'error';
    status.textContent = '无法打开支付宝付款';
    description.textContent = message;
    nextStep.textContent = '请返回聊天窗口检查订单状态。如果尚未付款，请使用支付宝重新打开原付款链接。';
  }

  function openPayment(){
    var bridge = window.AlipayJSBridge;
    if (launched || !bridge || typeof bridge.call !== 'function') return;
    clearTimeout(timer);
    document.removeEventListener('AlipayJSBridgeReady', openPayment, false);
    launched = true;
    timer = setTimeout(function(){
      if (!document.hidden) showFailure('等待付款页面响应超时，请确认支付宝是否已打开。');
    }, 8000);
    try {
      bridge.call('startApp', {
        appId: '20000123',
        param: {
          actionType: 'scan',
          u: userId,
          a: money,
          m: remark,
          biz_data: { s: 'money', u: userId, a: money, m: remark }
        }
      }, function(result){
        clearTimeout(timer);
        if (!launched) return;
        if (result && (result.success === false || (result.error && String(result.error) !== '0') || (result.errorCode && String(result.errorCode) !== '0'))) {
          showFailure('支付宝未能打开付款页面。');
          return;
        }
        status.textContent = '请在支付宝付款';
        description.textContent = '已发起付款页面跳转，请按支付宝提示操作。';
      });
    } catch(e) {
      showFailure('支付宝付款页面唤起失败。');
    }
  }

  document.addEventListener('visibilitychange', function(){
    if (launched && document.hidden) clearTimeout(timer);
  });
  document.addEventListener('resume', function(){
    if (!launched) return;
    clearTimeout(timer);
    try { window.AlipayJSBridge.call('exitApp'); } catch(e) {}
  }, false);

  document.addEventListener('AlipayJSBridgeReady', openPayment, false);
  timer = setTimeout(function(){
    showFailure('当前环境未能连接支付宝，请确认正在使用支付宝打开此链接。');
  }, 5000);
  openPayment();
})();
</script>
</body>
</html>`))

func (s *Server) confirmEpayRequest(r *http.Request, writeOrder bool) bool {
	db := s.adapterManager.GetDatabase()
	settings, err := db.GetPaymentSettings()
	if err != nil {
		return false
	}
	provider, err := payment.NewEpayProvider(settings.Epay, nil)
	if err != nil {
		return false
	}
	result, err := provider.VerifyNotify(r)
	if err != nil || result == nil || result.Status != "paid" {
		if result != nil && strings.TrimSpace(result.OrderNo) != "" {
			_ = db.AppendPaymentEvent(result.OrderNo, "provider_rejected", errString(err), result.Raw)
		}
		return false
	}
	if !writeOrder {
		order, err := db.GetPaymentOrder(result.OrderNo)
		if err != nil || order == nil || !strings.EqualFold(order.Provider, "epay") || !strings.EqualFold(order.Method, result.Method) || order.AmountCents != result.AmountCents {
			return false
		}
		return true
	}
	order, alreadyPaid, err := db.ConfirmProviderPayment(config.ProviderPaymentConfirmation{OrderNo: result.OrderNo, Provider: "epay", Method: result.Method, AmountCents: result.AmountCents, ProviderOrderNo: result.ProviderOrderNo, Raw: result.Raw, PaidAt: result.PaidAt})
	if err != nil || order == nil {
		return false
	}
	message := "支付成功"
	if alreadyPaid {
		message = "支付已确认"
	}
	payment.DefaultWaitHub.Resolve(order.OrderNo, payment.PaymentResult{Status: "paid", OrderNo: order.OrderNo, Provider: order.Provider, Method: order.Method, Subject: order.Subject, AmountCents: order.AmountCents, PointsAmount: order.PointsAmount, PayURL: order.PayURL, QRCode: order.QRCode, ProviderOrderNo: order.ProviderOrderNo, Message: message})
	return true
}

func (s *Server) handlePaymentOrderQuery(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		s.jsonError(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	orderNo := strings.TrimSuffix(strings.TrimPrefix(r.URL.Path, "/api/payments/orders/"), "/query")
	orderNo = strings.Trim(orderNo, "/")
	if orderNo == "" || strings.Contains(orderNo, "/") {
		s.jsonError(w, "订单号不能为空", http.StatusBadRequest)
		return
	}
	db := s.adapterManager.GetDatabase()
	order, err := db.GetPaymentOrder(orderNo)
	if err == sql.ErrNoRows {
		s.jsonError(w, "订单不存在", http.StatusNotFound)
		return
	}
	if err != nil {
		s.jsonError(w, "获取支付订单失败: "+err.Error(), http.StatusInternalServerError)
		return
	}
	settings, err := db.GetPaymentSettings()
	if err != nil {
		s.jsonError(w, "获取支付设置失败: "+err.Error(), http.StatusInternalServerError)
		return
	}
	var queryResult *payment.ProviderQueryResult
	switch strings.ToLower(strings.TrimSpace(order.Provider)) {
	case "epay":
		provider, err := payment.NewEpayProvider(settings.Epay, nil)
		if err != nil {
			s.jsonError(w, "易支付配置无效: "+err.Error(), http.StatusBadRequest)
			return
		}
		queryResult, err = provider.QueryOrder(order.OrderNo, order.ProviderOrderNo)
	case "alipay_bill":
		provider, err := payment.NewAlipayBillProvider(settings.AlipayBill, nil)
		if err != nil {
			s.jsonError(w, "支付宝账单配置无效: "+err.Error(), http.StatusBadRequest)
			return
		}
		queryResult, err = provider.QueryOrderWithAmount(order.OrderNo, order.ProviderOrderNo, order.AmountCents)
	default:
		s.jsonError(w, "仅支持查询可主动查询的第三方订单", http.StatusBadRequest)
		return
	}
	if err != nil {
		s.jsonError(w, "查询第三方订单失败: "+err.Error(), http.StatusBadRequest)
		return
	}
	if queryResult.Status == "paid" {
		amount := queryResult.AmountCents
		method := strings.TrimSpace(queryResult.Method)
		if method == "" {
			method = order.Method
		}
		if amount <= 0 || method == "" {
			s.jsonError(w, "查询结果缺少金额或支付方式", http.StatusBadRequest)
			return
		}
		paidAt := queryResult.PaidAt
		if paidAt.IsZero() {
			paidAt = time.Now()
		}
		confirmation := config.ProviderPaymentConfirmation{OrderNo: order.OrderNo, Provider: order.Provider, Method: method, AmountCents: amount, ProviderOrderNo: queryResult.ProviderOrderNo, Raw: queryResult.Raw, PaidAt: paidAt}
		var confirmed *config.PaymentOrder
		var confirmErr error
		if strings.EqualFold(order.Provider, "alipay_bill") {
			record := &config.AlipayBillRecord{ProviderOrderNo: queryResult.ProviderOrderNo, AmountCents: amount, Direction: "IN", PaidAt: paidAt, Raw: queryResult.Raw}
			confirmed, _, confirmErr = db.ConfirmAlipayBillPayment(record, confirmation)
		} else {
			confirmed, _, confirmErr = db.ConfirmProviderPayment(confirmation)
		}
		if confirmErr != nil {
			s.jsonError(w, "确认支付失败: "+confirmErr.Error(), http.StatusBadRequest)
			return
		}
		order = confirmed
		payment.DefaultWaitHub.Resolve(order.OrderNo, payment.PaymentResult{Status: "paid", OrderNo: order.OrderNo, Provider: order.Provider, Method: order.Method, Subject: order.Subject, AmountCents: order.AmountCents, PointsAmount: order.PointsAmount, PayURL: order.PayURL, QRCode: order.QRCode, ProviderOrderNo: order.ProviderOrderNo, Message: "支付成功"})
	}
	s.jsonResponse(w, map[string]interface{}{"order": order, "query": queryResult})
}

func publicPaymentSettings(settings *config.PaymentSettings) config.PaymentSettings {
	result := config.NormalizePaymentSettings(settings)
	result.Epay.HasKey = strings.TrimSpace(result.Epay.Key) != ""
	result.Epay.HasPlatformKey = strings.TrimSpace(result.Epay.PlatformPublicKey) != ""
	result.Epay.HasMerchantKey = strings.TrimSpace(result.Epay.MerchantPrivateKey) != ""
	result.Epay.Key = ""
	result.Epay.PlatformPublicKey = ""
	result.Epay.MerchantPrivateKey = ""
	result.AlipayBill.HasPrivateKey = strings.TrimSpace(result.AlipayBill.PrivateKey) != ""
	result.AlipayBill.HasAlipayPublicKey = strings.TrimSpace(result.AlipayBill.AlipayPublicKey) != ""
	result.AlipayBill.HasAppAuthToken = strings.TrimSpace(result.AlipayBill.AppAuthToken) != ""
	result.AlipayBill.PrivateKey = ""
	result.AlipayBill.AlipayPublicKey = ""
	result.AlipayBill.AppAuthToken = ""
	return result
}

func errString(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}

func intQueryValue(value string, fallback int) int {
	if strings.TrimSpace(value) == "" {
		return fallback
	}
	parsed, err := strconv.Atoi(value)
	if err != nil {
		return fallback
	}
	return parsed
}
