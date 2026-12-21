package qq_office

import (
	"context"
	"fmt"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"
)

var (
	qqOfficeMarkdownImagePattern = regexp.MustCompile(`(?i)!\[([^\]]*)\]\((https?://[^\s)]+)([^)]*)\)`)
	qqOfficeMarkdownImageSize    = regexp.MustCompile(`(?i)#\s*\d+\s*px`)
)

func newQQOfficeMarkdownImageClient() *http.Client {
	transport := &http.Transport{
		DialContext:           dialPublicQQOfficeImageHost,
		TLSHandshakeTimeout:   3 * time.Second,
		ResponseHeaderTimeout: 3 * time.Second,
		IdleConnTimeout:       30 * time.Second,
	}
	return &http.Client{
		Transport: transport,
		Timeout:   5 * time.Second,
		CheckRedirect: func(request *http.Request, via []*http.Request) error {
			if len(via) >= 5 || (request.URL.Scheme != "http" && request.URL.Scheme != "https") {
				return http.ErrUseLastResponse
			}
			return nil
		},
	}
}

func dialPublicQQOfficeImageHost(ctx context.Context, network, address string) (net.Conn, error) {
	host, port, err := net.SplitHostPort(address)
	if err != nil {
		return nil, err
	}
	addresses, err := net.DefaultResolver.LookupNetIP(ctx, "ip", host)
	if err != nil {
		return nil, err
	}
	if len(addresses) == 0 {
		return nil, fmt.Errorf("image host has no IP addresses")
	}
	for _, address := range addresses {
		address = address.Unmap()
		if !address.IsGlobalUnicast() || address.IsPrivate() || address.IsLoopback() || address.IsLinkLocalUnicast() || address.IsUnspecified() {
			return nil, fmt.Errorf("image host resolves to a non-public IP")
		}
	}
	return (&net.Dialer{Timeout: 3 * time.Second}).DialContext(ctx, network, net.JoinHostPort(addresses[0].String(), port))
}

func fetchQQOfficeMarkdownImageDimensions(client *http.Client, imageURL string) (int, int, error) {
	parsed, err := url.Parse(strings.TrimSpace(imageURL))
	if err != nil || parsed.Hostname() == "" || (parsed.Scheme != "http" && parsed.Scheme != "https") {
		return 0, 0, fmt.Errorf("invalid image URL")
	}
	if client == nil {
		return 0, 0, fmt.Errorf("image client is unavailable")
	}
	request, err := http.NewRequest(http.MethodGet, parsed.String(), nil)
	if err != nil {
		return 0, 0, err
	}
	response, err := client.Do(request)
	if err != nil {
		return 0, 0, err
	}
	defer response.Body.Close()
	if response.StatusCode < http.StatusOK || response.StatusCode >= http.StatusMultipleChoices {
		return 0, 0, fmt.Errorf("image server returned %s", response.Status)
	}
	config, _, err := image.DecodeConfig(io.LimitReader(response.Body, 2<<20))
	if err != nil || config.Width <= 0 || config.Height <= 0 {
		return 0, 0, fmt.Errorf("could not read image dimensions")
	}
	return config.Width, config.Height, nil
}

func addQQOfficeMarkdownImageDimensions(markdown string, dimensions func(string) (int, int, error)) string {
	if dimensions == nil {
		return markdown
	}
	return qqOfficeMarkdownImagePattern.ReplaceAllStringFunc(markdown, func(match string) string {
		parts := qqOfficeMarkdownImagePattern.FindStringSubmatch(match)
		if len(parts) != 4 || qqOfficeMarkdownImageSize.MatchString(parts[1]) {
			return match
		}
		width, height, err := dimensions(parts[2])
		if err != nil || width <= 0 || height <= 0 {
			return match
		}
		alt := strings.TrimSpace(parts[1])
		if alt != "" {
			alt += " "
		}
		return fmt.Sprintf("![%s#%dpx #%dpx](%s%s)", alt, width, height, parts[2], parts[3])
	})
}
