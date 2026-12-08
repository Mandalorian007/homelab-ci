// Package auth implements hl login: the OAuth 2.0 device authorization grant
// (RFC 8628) as served by Better Auth's device-authorization plugin.
package auth

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// ClientID identifies hl to Better Auth.
const ClientID = "hl-cli"

// DeviceCodeGrant is the grant_type used when polling for the token.
const DeviceCodeGrant = "urn:ietf:params:oauth:grant-type:device_code"

// Code is the response of POST /api/auth/device/code.
type Code struct {
	DeviceCode              string `json:"device_code"`
	UserCode                string `json:"user_code"`
	VerificationURI         string `json:"verification_uri"`
	VerificationURIComplete string `json:"verification_uri_complete,omitempty"`
	ExpiresIn               int    `json:"expires_in"`
	Interval                int    `json:"interval"`
}

// URL is the page the user should open: the complete URL when the server
// provides one.
func (c *Code) URL() string {
	if c.VerificationURIComplete != "" {
		return c.VerificationURIComplete
	}
	return c.VerificationURI
}

// Token is a successful response of POST /api/auth/device/token.
type Token struct {
	AccessToken string `json:"access_token"`
	TokenType   string `json:"token_type"`
	ExpiresIn   int    `json:"expires_in"`
	Scope       string `json:"scope"`
}

// Error is an OAuth error response, e.g. access_denied or expired_token.
type Error struct {
	Code        string `json:"error"`
	Description string `json:"error_description"`
}

func (e *Error) Error() string {
	switch e.Code {
	case "access_denied":
		return "login was denied in the browser"
	case "expired_token":
		return "the login code expired; run hl login again"
	}
	if e.Description != "" {
		return e.Code + ": " + e.Description
	}
	return e.Code
}

// DeviceFlow talks to one server's Better Auth endpoints.
type DeviceFlow struct {
	Server string
	HTTP   *http.Client
	// Sleep waits between polls. Tests replace it.
	Sleep func(ctx context.Context, d time.Duration) error
}

// NewDeviceFlow returns a DeviceFlow for server.
func NewDeviceFlow(server string) *DeviceFlow {
	return &DeviceFlow{
		Server: strings.TrimRight(server, "/"),
		HTTP:   &http.Client{Timeout: 30 * time.Second},
		Sleep:  sleepCtx,
	}
}

func sleepCtx(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

func (f *DeviceFlow) post(ctx context.Context, path string, body any) (int, []byte, error) {
	b, _ := json.Marshal(body)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, f.Server+path, bytes.NewReader(b))
	if err != nil {
		return 0, nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	resp, err := f.HTTP.Do(req)
	if err != nil {
		return 0, nil, fmt.Errorf("cannot reach %s: %w", f.Server, err)
	}
	defer resp.Body.Close()
	rb, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	return resp.StatusCode, rb, err
}

// RequestCode starts the flow.
func (f *DeviceFlow) RequestCode(ctx context.Context) (*Code, error) {
	status, b, err := f.post(ctx, "/api/auth/device/code", map[string]string{"client_id": ClientID})
	if err != nil {
		return nil, err
	}
	if status != http.StatusOK {
		return nil, oauthError(status, b)
	}
	var c Code
	if err := json.Unmarshal(b, &c); err != nil {
		return nil, fmt.Errorf("decode device code: %w", err)
	}
	if c.DeviceCode == "" || c.UserCode == "" {
		return nil, fmt.Errorf("server returned an incomplete device code")
	}
	if c.Interval <= 0 {
		c.Interval = 5
	}
	return &c, nil
}

// Poll waits for the user to approve the code, honouring interval, slow_down
// and authorization_pending, until the code expires or ctx ends.
func (f *DeviceFlow) Poll(ctx context.Context, c *Code) (*Token, error) {
	interval := time.Duration(c.Interval) * time.Second
	if c.ExpiresIn > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, time.Duration(c.ExpiresIn)*time.Second)
		defer cancel()
	}
	for {
		if err := f.Sleep(ctx, interval); err != nil {
			if ctx.Err() == context.DeadlineExceeded {
				return nil, &Error{Code: "expired_token"}
			}
			return nil, err
		}
		status, b, err := f.post(ctx, "/api/auth/device/token", map[string]string{
			"grant_type":  DeviceCodeGrant,
			"device_code": c.DeviceCode,
			"client_id":   ClientID,
		})
		if err != nil {
			if ctx.Err() != nil {
				continue // handled by Sleep on the next turn
			}
			return nil, err
		}
		if status == http.StatusOK {
			var t Token
			if err := json.Unmarshal(b, &t); err != nil {
				return nil, fmt.Errorf("decode token: %w", err)
			}
			if t.AccessToken == "" {
				return nil, fmt.Errorf("server returned no access token")
			}
			return &t, nil
		}
		oe := oauthError(status, b)
		switch oe.Code {
		case "authorization_pending":
			continue
		case "slow_down":
			interval += 5 * time.Second
			continue
		default:
			return nil, oe
		}
	}
}

func oauthError(status int, b []byte) *Error {
	var e Error
	if json.Unmarshal(b, &e) == nil && e.Code != "" {
		return &e
	}
	// Better Auth sometimes wraps errors as {"message": ..., "code": ...}.
	var alt struct{ Message, Code string }
	if json.Unmarshal(b, &alt) == nil && (alt.Message != "" || alt.Code != "") {
		return &Error{Code: strings.ToLower(alt.Code), Description: alt.Message}
	}
	return &Error{Code: "http_error", Description: fmt.Sprintf("HTTP %d", status)}
}
