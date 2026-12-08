// Package native is a placeholder for the `native` template (deploy.sh on
// the host), which arrives in milestone 2.
package native

import (
	"context"
	"errors"

	"github.com/Mandalorian007/homelab-ci/cli/internal/agent"
	"github.com/Mandalorian007/homelab-ci/cli/internal/api"
)

// ErrNotSupported is returned for every native job in milestone 1.
var ErrNotSupported = errors.New("the native template is not supported until milestone 2; use template: docker")

// Executor rejects native jobs.
type Executor struct{}

var _ agent.Executor = Executor{}

// Steps implements agent.Executor.
func (Executor) Steps(*api.AgentJob) []string { return nil }

// Execute implements agent.Executor.
func (Executor) Execute(context.Context, *api.AgentJob, agent.Reporter) agent.Outcome {
	return agent.Outcome{Status: api.JobFailed, Err: ErrNotSupported}
}
