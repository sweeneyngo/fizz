// Package contracts implements provider protocols.
package contracts

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"
)

var (
	ErrTooLarge = errors.New("Immich or its proxy rejected the file size (HTTP 413)")
	ErrCredits  = errors.New("X rejected the request for insufficient credits. Billing unchanged")
	ErrAuth     = errors.New("provider authorization required")
	ErrProvider = errors.New("provider rejected operation")
	ErrRate     = errors.New("provider rate limited")
	id          = regexp.MustCompile("^[a-zA-Z0-9_-]{1,128}$")
)

// ErrDenied is one refused request. It says nothing about the saved grant.
var ErrDenied = errors.New("provider refused this request")
var errUnauthorized = fmt.Errorf("%w (HTTP 401)", ErrDenied)

type Client struct {
	Transport http.RoundTripper
	RetryAt   time.Time
}

func (c *Client) call(method, endpoint, kind, header, key string, body []byte, out any) error {
	return c.do(method, endpoint, kind, header, key, bytes.NewReader(body), int64(len(body)), 10*time.Second, out)
}
func (c *Client) do(method, endpoint, kind, header, key string, body io.Reader, size int64, timeout time.Duration, out any) error {
	if c.Transport == nil || key == "" {
		return ErrAuth
	}
	if time.Now().Before(c.RetryAt) {
		return ErrRate
	}
	req, e := http.NewRequest(method, endpoint, body)
	if e != nil {
		return ErrProvider
	}
	req.ContentLength = size
	req.Header.Set(header, key)
	if kind != "" {
		req.Header.Set("Content-Type", kind)
	}
	h := http.Client{Timeout: timeout, Transport: c.Transport, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	res, e := h.Do(req)
	if e != nil {
		return ErrProvider
	}
	defer res.Body.Close()
	switch res.StatusCode {
	case http.StatusBadRequest:
		// A failed refresh is not necessarily revocation. Only discard a grant
		// when the token endpoint explicitly identifies it as invalid.
		if method == http.MethodPost && endpoint == xBase+"/oauth2/token" {
			var failure struct {
				Error       string `json:"error"`
				Description string `json:"error_description"`
			}
			data, err := io.ReadAll(io.LimitReader(res.Body, 8193))
			// X reports a used or revoked refresh token as an invalid request.
			if err == nil && len(data) <= 8192 && json.Unmarshal(data, &failure) == nil &&
				(failure.Error == "invalid_grant" || failure.Error == "invalid_request" && strings.HasPrefix(failure.Description, "Value passed for the token was invalid")) {
				return ErrAuth
			}
		}
	case 413:
		return ErrTooLarge
	case 402:
		return ErrCredits
	case 401:
		return errUnauthorized
	case 403:
		return ErrDenied
	case 429:
		delay := time.Minute
		if n, e := strconv.Atoi(res.Header.Get("Retry-After")); e == nil && n > 0 && n <= 86400 {
			delay = time.Duration(n) * time.Second
		} else if t, e := http.ParseTime(res.Header.Get("Retry-After")); e == nil && time.Until(t) > 0 {
			delay = time.Until(t)
		} else if n, e := strconv.ParseInt(res.Header.Get("x-rate-limit-reset"), 10, 64); e == nil && n > time.Now().Unix() {
			delay = time.Until(time.Unix(n, 0))
		}
		c.RetryAt = time.Now().Add(delay)
		return ErrRate
	case 200, 201:
		if thumb, ok := out.(*immichThumbnail); ok {
			data, err := io.ReadAll(io.LimitReader(res.Body, (2<<20)+1))
			if err != nil || len(data) > 2<<20 {
				return ErrProvider
			}
			switch http.DetectContentType(data) {
			case "image/jpeg", "image/png", "image/webp":
				*thumb = data
				return nil
			}
			return ErrProvider
		}
		data, e := io.ReadAll(io.LimitReader(res.Body, 2<<20))
		if e == nil && json.Unmarshal(data, out) == nil {
			return nil
		}
	}
	return ErrProvider
}
