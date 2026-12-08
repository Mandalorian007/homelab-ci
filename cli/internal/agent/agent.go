// Package agent is the device agent: it heartbeats, claims deploy jobs from
// the control plane one at a time, runs them with a template executor, and
// streams masked logs and step status back.
package agent

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"strings"
	"time"

	"github.com/Mandalorian007/homelab-ci/cli/internal/api"
)

// Reporter is what a template uses to report progress for one job.
type Reporter interface {
	// Step runs fn as the named step, marking it running, then succeeded or
	// failed, and PATCHing the job's steps on each change.
	Step(name string, fn func() error) error
	// Skip marks a step as skipped.
	Skip(name string)
	// AddStep appends a step that wasn't known up front (e.g. rollback).
	AddStep(name string)
	// Logf writes a masked line to the job log on the system stream.
	Logf(format string, args ...any)
	// Output returns a writer for command output on stream (stdout or
	// stderr). Every line is masked. Close it when the command ends.
	Output(stream api.LogStream) io.WriteCloser
	// Mask adds secret values to the job's masker.
	Mask(values ...string)
}

// Outcome is how a job ended.
type Outcome struct {
	Status api.JobStatus // succeeded | failed | rolled_back
	Err    error
}

// Executor runs one template.
type Executor interface {
	// Steps lists the job's steps up front, so the UI can show them pending.
	Steps(job *api.AgentJob) []string
	Execute(ctx context.Context, job *api.AgentJob, rep Reporter) Outcome
}

// Agent is the claim loop.
type Agent struct {
	API       api.AgentAPI
	Executors map[api.Template]Executor
	Name      string // device name, for logs
	Version   string
	Platform  string
	Labels    []string
	Log       *slog.Logger

	HeartbeatInterval time.Duration // default 15s
	ClaimInterval     time.Duration // default 5s
	LogFlushInterval  time.Duration // default 1s
	MinBackoff        time.Duration // default 1s
	MaxBackoff        time.Duration // default 60s
	JobTimeout        time.Duration // default 60m
}

// ErrUnauthorized means the control plane rejected the agent token.
var ErrUnauthorized = errors.New("the control plane rejected this agent's token; the device may have been revoked (run hl agent enroll --force)")

func (a *Agent) defaults() {
	if a.HeartbeatInterval == 0 {
		a.HeartbeatInterval = 15 * time.Second
	}
	if a.ClaimInterval == 0 {
		a.ClaimInterval = 5 * time.Second
	}
	if a.LogFlushInterval == 0 {
		a.LogFlushInterval = time.Second
	}
	if a.MinBackoff == 0 {
		a.MinBackoff = time.Second
	}
	if a.MaxBackoff == 0 {
		a.MaxBackoff = 60 * time.Second
	}
	if a.JobTimeout == 0 {
		a.JobTimeout = 60 * time.Minute
	}
	if a.Log == nil {
		a.Log = slog.New(slog.NewTextHandler(io.Discard, nil))
	}
}

// Run claims and runs jobs until ctx is cancelled. A running job is allowed
// to finish after ctx ends; cancelling hard aborts it. Run returns nil on a
// clean stop, or ErrUnauthorized if the token is rejected.
func (a *Agent) Run(ctx, hard context.Context) error {
	a.defaults()
	hbCtx, stopHB := context.WithCancel(hard)
	defer stopHB()
	go a.heartbeatLoop(hbCtx)

	a.Log.Info("agent started", "version", a.Version, "platform", a.Platform, "labels", a.Labels)
	backoff := time.Duration(0)
	for {
		if ctx.Err() != nil {
			a.Log.Info("agent stopped")
			return nil
		}
		job, err := a.API.AgentClaimJob(ctx)
		if err != nil {
			if ctx.Err() != nil {
				continue
			}
			if isUnauthorized(err) {
				return ErrUnauthorized
			}
			backoff = nextBackoff(backoff, a.MinBackoff, a.MaxBackoff)
			a.Log.Warn("claim failed, retrying", "error", err.Error(), "retryIn", backoff.String())
			sleep(ctx, backoff)
			continue
		}
		if backoff > 0 {
			a.Log.Info("reconnected to the control plane")
			backoff = 0
		}
		if job == nil {
			sleep(ctx, a.ClaimInterval)
			continue
		}
		a.runJob(hard, job)
	}
}

func (a *Agent) heartbeatLoop(ctx context.Context) {
	failing := false
	rejected := "" // last rejectedLabels warned about, so it's logged once per change
	for {
		hctx, cancel := context.WithTimeout(ctx, 10*time.Second)
		version, platform := a.Version, a.Platform
		// Labels are sent so the server matches the device's config; nil
		// (not enrolled with labels) leaves the server's labels alone.
		res, err := a.API.AgentHeartbeat(hctx, api.HeartbeatRequest{Version: &version, Platform: &platform, Labels: a.Labels})
		cancel()
		if err == nil {
			if r := strings.Join(res.RejectedLabels, ","); r != rejected {
				rejected = r
				if r != "" {
					a.Log.Warn("server dropped labels that match another device's name; deploys targeting them won't come here",
						"rejectedLabels", res.RejectedLabels, "labels", res.Labels)
				}
			}
		}
		switch {
		case err != nil && ctx.Err() == nil && !failing:
			a.Log.Warn("heartbeat failed", "error", err.Error())
			failing = true
		case err == nil && failing:
			a.Log.Info("heartbeat ok")
			failing = false
		}
		if !sleep(ctx, a.HeartbeatInterval) {
			return
		}
	}
}

// runJob executes one job end to end and reports its final status.
func (a *Agent) runJob(ctx context.Context, job *api.AgentJob) {
	log := a.Log.With("deploy", job.Id, "repo", job.Repo, "sha", shortSha(job.Sha))
	log.Info("job claimed", "template", job.Config.Template)

	jr := newJobRun(ctx, a.API, job.Id, a.LogFlushInterval, log)
	jr.Mask(job.CloneToken)

	exec := a.Executors[job.Config.Template]
	if exec != nil {
		jr.setSteps(exec.Steps(job))
	}
	running := api.JobRunning
	jr.patch(api.UpdateJobRequest{Status: &running, Steps: jr.snapshot()})
	jr.Logf("deploy #%d: %s@%s on %s (%s template), agent %s", job.Id, job.Repo, shortSha(job.Sha), a.Name, job.Config.Template, a.Version)

	var out Outcome
	if exec == nil {
		out = Outcome{Status: api.JobFailed, Err: fmt.Errorf("unknown template %q", job.Config.Template)}
	} else {
		jctx, cancel := context.WithTimeout(ctx, a.JobTimeout)
		out = runSafely(jctx, exec, job, jr)
		cancel()
	}
	if out.Status == "" {
		out.Status = api.JobSucceeded
		if out.Err != nil {
			out.Status = api.JobFailed
		}
	}
	var errMsg *string
	if out.Err != nil {
		msg := jr.masker.Mask(out.Err.Error())
		errMsg = &msg
		jr.Logf("error: %s", msg)
	}
	jr.Logf("deploy #%d %s", job.Id, out.Status)
	jr.closeLogs()
	jr.finalize(out.Status, errMsg)
	log.Info("job finished", "status", out.Status)
}

// runSafely turns a template panic into a failed job instead of killing the agent.
func runSafely(ctx context.Context, exec Executor, job *api.AgentJob, rep Reporter) (out Outcome) {
	defer func() {
		if r := recover(); r != nil {
			out = Outcome{Status: api.JobFailed, Err: fmt.Errorf("internal error: %v", r)}
		}
	}()
	return exec.Execute(ctx, job, rep)
}

func isUnauthorized(err error) bool { return api.IsStatus(err, 401) }

func nextBackoff(cur, minB, max time.Duration) time.Duration {
	if cur == 0 {
		return minB
	}
	cur *= 2
	if cur > max {
		return max
	}
	return cur
}

// sleep waits for d or until ctx ends. It reports whether the full wait passed.
func sleep(ctx context.Context, d time.Duration) bool {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-t.C:
		return true
	}
}

func shortSha(s string) string {
	if len(s) > 7 {
		return s[:7]
	}
	return s
}
