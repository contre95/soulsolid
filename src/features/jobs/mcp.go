// This file exposes jobs over the Model Context Protocol.
package jobs

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/contre95/soulsolid/src/access"
	"github.com/contre95/soulsolid/src/music"
	"github.com/contre95/soulsolid/src/presenter/mcp/tool"
)

type listInput struct {
	Status string `json:"status,omitempty" jsonschema:"pending, running, completed, failed or cancelled"`
}

type logsInput struct {
	ID   string `json:"id" jsonschema:"job ID"`
	Tail int    `json:"tail,omitempty" jsonschema:"trailing lines to return, default 200, max 2000"`
}

func summary(j *music.Job) map[string]any {
	return map[string]any{
		"id": j.ID, "type": j.Type, "name": j.Name, "status": j.Status, "progress": j.Progress,
		"message": j.Message, "error": j.Error, "created_at": j.CreatedAt, "updated_at": j.UpdatedAt,
	}
}

func (s *Service) find(id string) (*music.Job, error) {
	job, ok := s.GetJob(id)
	if !ok {
		return nil, errors.New("job not found")
	}
	return job, nil
}

// tailLines returns the last n lines of s.
func tailLines(s string, n int) string {
	lines := strings.Split(strings.TrimRight(s, "\n"), "\n")
	if len(lines) <= n {
		return s
	}
	return fmt.Sprintf("[showing last %d of %d lines]\n", n, len(lines)) + strings.Join(lines[len(lines)-n:], "\n")
}

// RegisterMCPTools registers the job tools.
func (s *Service) RegisterMCPTools(srv *tool.Server) {
	tool.Add(srv, access.JobsRead, tool.Read, "list_jobs", "List background jobs.",
		func(_ context.Context, in listInput) (any, error) {
			out := []map[string]any{}
			for _, job := range s.GetJobs() {
				if in.Status == "" || job.Status == music.JobStatus(in.Status) {
					out = append(out, summary(job))
				}
			}
			return out, nil
		})

	tool.Add(srv, access.JobsRead, tool.Read, "get_job", "Get a job's status and progress.",
		func(_ context.Context, in tool.ID) (any, error) {
			job, err := s.find(in.ID)
			if err != nil {
				return nil, err
			}
			return summary(job), nil
		})

	tool.Add(srv, access.JobsRead, tool.Read, "get_job_logs", "Read the last lines of a job's log.",
		func(_ context.Context, in logsInput) (any, error) {
			job, err := s.find(in.ID)
			if err != nil {
				return nil, err
			}
			if job.LogPath == "" {
				return "No logs for this job.", nil
			}
			content, err := os.ReadFile(job.LogPath)
			if err != nil {
				return nil, fmt.Errorf("failed to read log file: %w", err)
			}
			tail := in.Tail
			if tail < 1 {
				tail = 200
			}
			return tool.Truncate(tailLines(string(content), min(tail, 2000))), nil
		})

	tool.Add(srv, access.JobsWrite, tool.Write, "calculate_metrics", "Start a job that recalculates the dashboard metrics.",
		func(_ context.Context, _ tool.None) (any, error) {
			return tool.Job(s.StartJob("calculate_metrics", "calculate_metrics", nil))
		})

	tool.Add(srv, access.JobsWrite, tool.Write, "cancel_job", "Cancel a pending or running job.",
		func(_ context.Context, in tool.ID) (any, error) { return tool.Done(s.CancelJob(in.ID)) })

	tool.Add(srv, access.JobsWrite, tool.Destructive, "clear_finished_jobs", "Remove finished jobs from the history.",
		func(_ context.Context, _ tool.None) (any, error) { return tool.Done(s.ClearFinishedJobs()) })
}
