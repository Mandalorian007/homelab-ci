// Package api is the client for the homelab-ci control plane (/api/v1).
//
// API is the interface the rest of hl uses. Client implements it on top of
// the oapi-codegen client in ./gen, generated from openapi/openapi.json: the
// generated code owns paths, methods, parameters and wire types; this file
// adds auth, status-code handling and the {"error":{"code","message"}}
// envelope.
package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/Mandalorian007/homelab-ci/cli/internal/api/gen"
)

// API is every control-plane operation hl uses.
type API interface {
	UserAPI
	AgentAPI
}

// UserAPI is called with a user session token.
type UserAPI interface {
	GetMe(ctx context.Context) (*Me, error)
	ListServices(ctx context.Context) ([]Service, error)
	GetService(ctx context.Context, owner, repo string) (*ServiceDetail, error)
	RedeployService(ctx context.Context, owner, repo string) (*Deploy, error)
	RollbackService(ctx context.Context, owner, repo string, req RollbackRequest) (*Deploy, error)
	GetDeploy(ctx context.Context, id int) (*Deploy, error)
	// GetDeployLogs returns lines with id > after, oldest first, one page
	// at a time. Poll with the returned NextAfter until Done.
	GetDeployLogs(ctx context.Context, id int, after int) (*DeployLogs, error)
	ListDevices(ctx context.Context) ([]Device, error)
	CreateDevice(ctx context.Context, req CreateDeviceRequest) (*CreatedDevice, error)
	DeleteDevice(ctx context.Context, id string) error
}

// AgentAPI is called with an agent token (hlagent_…).
type AgentAPI interface {
	AgentHeartbeat(ctx context.Context, req HeartbeatRequest) (*HeartbeatResponse, error)
	// AgentClaimJob returns nil, nil when there is no job (HTTP 204).
	AgentClaimJob(ctx context.Context) (*AgentJob, error)
	AgentAppendLogs(ctx context.Context, jobID int, req AppendLogsRequest) (*AppendLogsResponse, error)
	AgentUpdateJob(ctx context.Context, jobID int, req UpdateJobRequest) (*UpdateJobResponse, error)
}

// Client implements API with the generated client.
type Client struct {
	server string
	gen    *gen.Client
}

var _ API = (*Client)(nil)

// New returns a Client for server (e.g. https://hl.example.com, without
// /api/v1) using token as the bearer token.
func New(server, token, userAgent string) *Client {
	server = strings.TrimRight(server, "/")
	editor := func(_ context.Context, req *http.Request) error {
		req.Header.Set("Accept", "application/json")
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		if userAgent != "" {
			req.Header.Set("User-Agent", userAgent)
		}
		return nil
	}
	g, err := gen.NewClient(server+"/",
		gen.WithHTTPClient(&http.Client{Timeout: 30 * time.Second}),
		gen.WithRequestEditorFn(editor))
	if err != nil {
		// NewClient only fails on a bad option; ours are static.
		panic(err)
	}
	return &Client{server: server, gen: g}
}

// Error is a non-2xx response from the API, or a transport failure.
type Error struct {
	Status  int    // HTTP status, 0 for network errors
	Code    string // machine-readable code from the error envelope
	Message string
}

func (e *Error) Error() string { return e.Message }

// IsNetwork reports whether err is a transport failure or a 5xx, i.e. the
// server is down or unreachable and the call can be retried.
func IsNetwork(err error) bool {
	var e *Error
	if errors.As(err, &e) {
		return e.Status == 0 || e.Status >= 500
	}
	return false
}

// IsStatus reports whether err is an API error with the given HTTP status.
func IsStatus(err error, status int) bool {
	var e *Error
	return errors.As(err, &e) && e.Status == status
}

func codeForStatus(status int) string {
	switch {
	case status == http.StatusBadRequest:
		return "bad_request"
	case status == http.StatusUnauthorized:
		return "unauthorized"
	case status == http.StatusForbidden:
		return "forbidden"
	case status == http.StatusNotFound:
		return "not_found"
	case status == http.StatusConflict:
		return "conflict"
	case status >= 500:
		return "server_error"
	default:
		return "http_" + strconv.Itoa(status)
	}
}

// parseError turns an error response into *Error. The API always answers
// with the Error schema, {"error":{"code","message"}}; anything else (a
// proxy's HTML page, say) falls back to the HTTP status.
func parseError(status int, body []byte) *Error {
	e := &Error{Status: status, Code: codeForStatus(status)}
	var env gen.Error
	if json.Unmarshal(body, &env) == nil && env.Error.Message != "" {
		e.Message = env.Error.Message
		if env.Error.Code != "" {
			e.Code = env.Error.Code
		}
		return e
	}
	e.Message = http.StatusText(status)
	if e.Message == "" {
		e.Message = "HTTP " + strconv.Itoa(status)
	}
	return e
}

func unwrapURLError(err error) error {
	var ue *url.Error
	if errors.As(err, &ue) {
		return ue.Err
	}
	return err
}

// call runs one generated request. It returns the status, after checking it
// is one of want (the spec's success codes for the operation), and decodes
// a JSON body into out when out is non-nil and the status isn't 204.
func (c *Client) call(ctx context.Context, op string, send func(context.Context) (*http.Response, error), out any, want ...int) (int, error) {
	resp, err := send(ctx)
	if err != nil {
		if ctx.Err() != nil {
			return 0, ctx.Err()
		}
		return 0, &Error{Code: "network_error", Message: fmt.Sprintf("cannot reach %s: %v", c.server, unwrapURLError(err))}
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(io.LimitReader(resp.Body, 32<<20))
	if err != nil {
		return resp.StatusCode, &Error{Status: resp.StatusCode, Code: "network_error", Message: err.Error()}
	}
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return resp.StatusCode, parseError(resp.StatusCode, b)
	}
	ok := false
	for _, w := range want {
		ok = ok || resp.StatusCode == w
	}
	if !ok {
		return resp.StatusCode, &Error{Status: resp.StatusCode, Code: "bad_response",
			Message: fmt.Sprintf("%s: unexpected HTTP %d", op, resp.StatusCode)}
	}
	if out != nil && resp.StatusCode != http.StatusNoContent {
		if err := json.Unmarshal(b, out); err != nil {
			return resp.StatusCode, &Error{Status: resp.StatusCode, Code: "bad_response",
				Message: fmt.Sprintf("%s: decode response: %v", op, err)}
		}
	}
	return resp.StatusCode, nil
}

// GetMe implements operation getMe.
func (c *Client) GetMe(ctx context.Context) (*Me, error) {
	var out Me
	_, err := c.call(ctx, "getMe", func(ctx context.Context) (*http.Response, error) {
		return c.gen.GetMe(ctx)
	}, &out, http.StatusOK)
	if err != nil {
		return nil, err
	}
	return &out, nil
}

// ListServices implements operation listServices.
func (c *Client) ListServices(ctx context.Context) ([]Service, error) {
	out := []Service{}
	_, err := c.call(ctx, "listServices", func(ctx context.Context) (*http.Response, error) {
		return c.gen.ListServices(ctx)
	}, &out, http.StatusOK)
	if err != nil {
		return nil, err
	}
	return out, nil
}

// GetService implements operation getService.
func (c *Client) GetService(ctx context.Context, owner, repo string) (*ServiceDetail, error) {
	var out ServiceDetail
	_, err := c.call(ctx, "getService", func(ctx context.Context) (*http.Response, error) {
		return c.gen.GetService(ctx, owner, repo)
	}, &out, http.StatusOK)
	if err != nil {
		return nil, err
	}
	return &out, nil
}

// RedeployService implements operation redeployService.
func (c *Client) RedeployService(ctx context.Context, owner, repo string) (*Deploy, error) {
	var out Deploy
	_, err := c.call(ctx, "redeployService", func(ctx context.Context) (*http.Response, error) {
		return c.gen.RedeployService(ctx, owner, repo)
	}, &out, http.StatusCreated)
	if err != nil {
		return nil, err
	}
	return &out, nil
}

// RollbackService implements operation rollbackService.
func (c *Client) RollbackService(ctx context.Context, owner, repo string, req RollbackRequest) (*Deploy, error) {
	var out Deploy
	_, err := c.call(ctx, "rollbackService", func(ctx context.Context) (*http.Response, error) {
		return c.gen.RollbackService(ctx, owner, repo, req)
	}, &out, http.StatusCreated)
	if err != nil {
		return nil, err
	}
	return &out, nil
}

// GetDeploy implements operation getDeploy.
func (c *Client) GetDeploy(ctx context.Context, id int) (*Deploy, error) {
	var out Deploy
	_, err := c.call(ctx, "getDeploy", func(ctx context.Context) (*http.Response, error) {
		return c.gen.GetDeploy(ctx, id)
	}, &out, http.StatusOK)
	if err != nil {
		return nil, err
	}
	return &out, nil
}

// GetDeployLogs implements operation getDeployLogs.
func (c *Client) GetDeployLogs(ctx context.Context, id int, after int) (*DeployLogs, error) {
	params := &gen.GetDeployLogsParams{}
	if after > 0 {
		params.After = &after
	}
	out := DeployLogs{Lines: []DeployLogLine{}}
	_, err := c.call(ctx, "getDeployLogs", func(ctx context.Context) (*http.Response, error) {
		return c.gen.GetDeployLogs(ctx, id, params)
	}, &out, http.StatusOK)
	if err != nil {
		return nil, err
	}
	return &out, nil
}

// ListDevices implements operation listDevices.
func (c *Client) ListDevices(ctx context.Context) ([]Device, error) {
	out := []Device{}
	_, err := c.call(ctx, "listDevices", func(ctx context.Context) (*http.Response, error) {
		return c.gen.ListDevices(ctx)
	}, &out, http.StatusOK)
	if err != nil {
		return nil, err
	}
	return out, nil
}

// CreateDevice implements operation createDevice.
func (c *Client) CreateDevice(ctx context.Context, req CreateDeviceRequest) (*CreatedDevice, error) {
	var out CreatedDevice
	_, err := c.call(ctx, "createDevice", func(ctx context.Context) (*http.Response, error) {
		return c.gen.CreateDevice(ctx, req)
	}, &out, http.StatusCreated)
	if err != nil {
		return nil, err
	}
	return &out, nil
}

// DeleteDevice implements operation deleteDevice. id must be a device UUID.
func (c *Client) DeleteDevice(ctx context.Context, id string) error {
	u, err := uuid.Parse(id)
	if err != nil {
		return &Error{Status: http.StatusBadRequest, Code: "bad_request", Message: fmt.Sprintf("invalid device id %q", id)}
	}
	_, err = c.call(ctx, "deleteDevice", func(ctx context.Context) (*http.Response, error) {
		return c.gen.DeleteDevice(ctx, u)
	}, nil, http.StatusNoContent)
	return err
}

// AgentHeartbeat implements operation agentHeartbeat.
func (c *Client) AgentHeartbeat(ctx context.Context, req HeartbeatRequest) (*HeartbeatResponse, error) {
	var out HeartbeatResponse
	_, err := c.call(ctx, "agentHeartbeat", func(ctx context.Context) (*http.Response, error) {
		return c.gen.AgentHeartbeat(ctx, req)
	}, &out, http.StatusOK)
	if err != nil {
		return nil, err
	}
	return &out, nil
}

// AgentClaimJob implements operation agentClaimJob.
func (c *Client) AgentClaimJob(ctx context.Context) (*AgentJob, error) {
	var out AgentJob
	status, err := c.call(ctx, "agentClaimJob", func(ctx context.Context) (*http.Response, error) {
		return c.gen.AgentClaimJob(ctx)
	}, &out, http.StatusOK, http.StatusNoContent)
	if err != nil {
		return nil, err
	}
	if status == http.StatusNoContent {
		return nil, nil
	}
	return &out, nil
}

// AgentAppendLogs implements operation agentAppendLogs.
func (c *Client) AgentAppendLogs(ctx context.Context, jobID int, req AppendLogsRequest) (*AppendLogsResponse, error) {
	var out AppendLogsResponse
	_, err := c.call(ctx, "agentAppendLogs", func(ctx context.Context) (*http.Response, error) {
		return c.gen.AgentAppendLogs(ctx, jobID, req)
	}, &out, http.StatusOK)
	if err != nil {
		return nil, err
	}
	return &out, nil
}

// AgentUpdateJob implements operation agentUpdateJob.
func (c *Client) AgentUpdateJob(ctx context.Context, jobID int, req UpdateJobRequest) (*UpdateJobResponse, error) {
	var out UpdateJobResponse
	_, err := c.call(ctx, "agentUpdateJob", func(ctx context.Context) (*http.Response, error) {
		return c.gen.AgentUpdateJob(ctx, jobID, req)
	}, &out, http.StatusOK)
	if err != nil {
		return nil, err
	}
	return &out, nil
}
