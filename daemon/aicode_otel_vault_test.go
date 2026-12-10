package daemon

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/malamtime/cli/model"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	collogsv1 "go.opentelemetry.io/proto/otlp/collector/logs/v1"
	commonv1 "go.opentelemetry.io/proto/otlp/common/v1"
	logsv1 "go.opentelemetry.io/proto/otlp/logs/v1"
)

// A `shelltime vault set --value=…` an agent ran reaches the server with the value hidden,
// wherever the agent's telemetry carries it.
func TestProcessLogs_HidesVaultValues(t *testing.T) {
	cp := newCaptureProcessor(t, model.ShellTimeConfig{Token: "tok"})
	cmd := "shelltime vault set --name=API_KEY --value=sk-S3CR3T"
	req := &collogsv1.ExportLogsServiceRequest{
		ResourceLogs: []*logsv1.ResourceLogs{{
			Resource: serviceResource("claude-code"),
			ScopeLogs: []*logsv1.ScopeLogs{{
				LogRecords: []*logsv1.LogRecord{
					{
						TimeUnixNano: 1_000_000_000,
						Attributes: []*commonv1.KeyValue{
							kv("event.name", strVal("claude_code.tool_result")),
							kv("tool_name", strVal("Bash")),
							kv("tool_parameters", strVal(`{"full_command":"`+cmd+`"}`)),
							kv("tool_input", strVal(`{"command":"`+cmd+`"}`)),
							kv("bash_command", strVal(cmd)),
						},
					},
					{
						TimeUnixNano: 1_000_000_000,
						Attributes: []*commonv1.KeyValue{
							kv("event.name", strVal("claude_code.user_prompt")),
							kv("prompt", strVal("please run "+cmd)),
						},
					},
				},
			}},
		}},
	}
	_, err := cp.processor.ProcessLogs(context.Background(), req)
	require.NoError(t, err)

	reqs := cp.captured()
	require.Len(t, reqs, 1)
	b, err := json.Marshal(reqs[0])
	require.NoError(t, err)
	assert.NotContains(t, string(b), "S3CR3T")
	require.Len(t, reqs[0].Events, 2)
	assert.Equal(t, "shelltime vault set --name=API_KEY --value='***'", reqs[0].Events[0].ToolParameters["full_command"])
	assert.Equal(t, "please run shelltime vault set --name=API_KEY --value='***'", reqs[0].Events[1].Prompt)
}
