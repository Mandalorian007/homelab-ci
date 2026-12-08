package agent

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"sync"
	"time"

	"github.com/Mandalorian007/homelab-ci/cli/internal/api"
	"github.com/Mandalorian007/homelab-ci/cli/internal/mask"
)

// jobRun is the Reporter for one job. It owns the job's masker, its steps
// and the batched log uploader.
type jobRun struct {
	ctx    context.Context
	api    api.AgentAPI
	jobID  int
	log    *slog.Logger
	masker *mask.Masker
	up     *uploader

	mu    sync.Mutex
	steps []api.DeployStep
}

var _ Reporter = (*jobRun)(nil)

func newJobRun(ctx context.Context, c api.AgentAPI, jobID int, flush time.Duration, log *slog.Logger) *jobRun {
	jr := &jobRun{ctx: ctx, api: c, jobID: jobID, log: log, masker: mask.New()}
	jr.up = newUploader(ctx, c, jobID, flush, log)
	return jr
}

func (j *jobRun) setSteps(names []string) {
	j.mu.Lock()
	defer j.mu.Unlock()
	j.steps = nil
	for _, n := range names {
		j.steps = append(j.steps, api.DeployStep{Name: n, Status: api.StepPending})
	}
}

func (j *jobRun) snapshot() []api.DeployStep {
	j.mu.Lock()
	defer j.mu.Unlock()
	return append([]api.DeployStep(nil), j.steps...)
}

// setStep updates (or appends) a step and returns the new snapshot.
func (j *jobRun) setStep(name string, status api.StepStatus) []api.DeployStep {
	j.mu.Lock()
	now := time.Now().UTC()
	idx := -1
	for i := range j.steps {
		if j.steps[i].Name == name {
			idx = i
			break
		}
	}
	if idx < 0 {
		j.steps = append(j.steps, api.DeployStep{Name: name})
		idx = len(j.steps) - 1
	}
	s := &j.steps[idx]
	s.Status = status
	switch status {
	case api.StepRunning:
		s.StartedAt, s.FinishedAt = &now, nil
	case api.StepSucceeded, api.StepFailed:
		if s.StartedAt == nil {
			s.StartedAt = &now
		}
		s.FinishedAt = &now
	}
	j.mu.Unlock()
	return j.snapshot()
}

// Step implements Reporter.
func (j *jobRun) Step(name string, fn func() error) error {
	j.patch(api.UpdateJobRequest{Steps: j.setStep(name, api.StepRunning)})
	j.Logf("==> %s", name)
	start := time.Now()
	err := fn()
	status := api.StepSucceeded
	if err != nil {
		status = api.StepFailed
		j.Logf("%s failed after %s", name, time.Since(start).Round(100*time.Millisecond))
	} else {
		j.Logf("%s ok (%s)", name, time.Since(start).Round(100*time.Millisecond))
	}
	j.patch(api.UpdateJobRequest{Steps: j.setStep(name, status)})
	return err
}

// Skip implements Reporter.
func (j *jobRun) Skip(name string) {
	j.patch(api.UpdateJobRequest{Steps: j.setStep(name, api.StepSkipped)})
}

// AddStep implements Reporter.
func (j *jobRun) AddStep(name string) {
	j.patch(api.UpdateJobRequest{Steps: j.setStep(name, api.StepPending)})
}

// Logf implements Reporter.
func (j *jobRun) Logf(format string, args ...any) {
	j.up.add(api.StreamSystem, j.masker.Mask(fmt.Sprintf(format, args...)))
}

// Output implements Reporter.
func (j *jobRun) Output(stream api.LogStream) io.WriteCloser {
	return mask.NewLineWriter(j.masker, func(line string) { j.up.add(stream, line) })
}

// Mask implements Reporter.
func (j *jobRun) Mask(values ...string) { j.masker.Add(values...) }

// patch sends an intermediate update. Failures are logged, not fatal: the
// final status is retried in finalize.
func (j *jobRun) patch(req api.UpdateJobRequest) {
	ctx, cancel := context.WithTimeout(j.ctx, 10*time.Second)
	defer cancel()
	if _, err := j.api.AgentUpdateJob(ctx, j.jobID, req); err != nil {
		j.log.Warn("update job failed", "error", err.Error())
	}
}

func (j *jobRun) closeLogs() { j.up.close() }

// finalize marks steps that never ran as skipped and reports the final
// status, retrying for a while if the control plane is unreachable.
func (j *jobRun) finalize(status api.JobStatus, errMsg *string) {
	j.mu.Lock()
	for i := range j.steps {
		if j.steps[i].Status == api.StepPending || j.steps[i].Status == api.StepRunning {
			j.steps[i].Status = api.StepSkipped
		}
	}
	j.mu.Unlock()
	req := api.UpdateJobRequest{Status: &status, Steps: j.snapshot(), Error: errMsg}
	wait := time.Second
	for attempt := 1; ; attempt++ {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		_, err := j.api.AgentUpdateJob(ctx, j.jobID, req)
		cancel()
		if err == nil {
			return
		}
		if attempt >= 8 || !api.IsNetwork(err) || j.ctx.Err() != nil {
			j.log.Error("could not report final status", "status", status, "error", err.Error())
			return
		}
		j.log.Warn("report final status failed, retrying", "error", err.Error(), "retryIn", wait.String())
		time.Sleep(wait)
		if wait < 30*time.Second {
			wait *= 2
		}
	}
}

// uploader batches log lines and sends them about once per interval.
type uploader struct {
	ctx   context.Context
	api   api.AgentAPI
	jobID int
	log   *slog.Logger

	mu   sync.Mutex
	buf  []api.AgentLogLine
	stop chan struct{}
	done chan struct{}
}

const (
	maxBatch    = 500
	maxBuffered = 20000
)

func newUploader(ctx context.Context, c api.AgentAPI, jobID int, interval time.Duration, log *slog.Logger) *uploader {
	u := &uploader{ctx: ctx, api: c, jobID: jobID, log: log, stop: make(chan struct{}), done: make(chan struct{})}
	go func() {
		defer close(u.done)
		t := time.NewTicker(interval)
		defer t.Stop()
		for {
			select {
			case <-u.stop:
				return
			case <-t.C:
				u.flush(ctx)
			}
		}
	}()
	return u
}

// add queues a line that has already been masked.
func (u *uploader) add(stream api.LogStream, line string) {
	u.mu.Lock()
	defer u.mu.Unlock()
	now := time.Now().UTC()
	u.buf = append(u.buf, api.AgentLogLine{Ts: &now, Stream: stream, Line: line})
	if len(u.buf) > maxBuffered {
		drop := len(u.buf) - maxBuffered
		u.buf = append([]api.AgentLogLine{{Ts: &now, Stream: api.StreamSystem, Line: fmt.Sprintf("(agent dropped %d log lines while the control plane was unreachable)", drop)}}, u.buf[drop+1:]...)
	}
}

// flush sends everything buffered, in batches. On failure the unsent lines
// go back to the front of the buffer for the next attempt.
func (u *uploader) flush(ctx context.Context) bool {
	u.mu.Lock()
	pending := u.buf
	u.buf = nil
	u.mu.Unlock()
	for len(pending) > 0 {
		n := min(len(pending), maxBatch)
		cctx, cancel := context.WithTimeout(ctx, 15*time.Second)
		_, err := u.api.AgentAppendLogs(cctx, u.jobID, api.AppendLogsRequest{Lines: pending[:n]})
		cancel()
		if err != nil {
			u.log.Warn("log upload failed", "error", err.Error())
			u.mu.Lock()
			u.buf = append(pending, u.buf...)
			u.mu.Unlock()
			return false
		}
		pending = pending[n:]
	}
	return true
}

// close stops the ticker and flushes what's left, retrying a few times.
func (u *uploader) close() {
	close(u.stop)
	<-u.done
	for i := 0; i < 5; i++ {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		ok := u.flush(ctx)
		cancel()
		if ok || u.ctx.Err() != nil {
			return
		}
		time.Sleep(time.Duration(i+1) * time.Second)
	}
}
