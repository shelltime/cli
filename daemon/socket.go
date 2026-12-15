package daemon

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net"
	"os"
	"runtime"
	"sync"
	"time"

	"github.com/ThreeDotsLabs/watermill"
	"github.com/ThreeDotsLabs/watermill/message"
	"github.com/malamtime/cli/agenthook"
	"github.com/malamtime/cli/model"
)

type SocketMessageType string

const (
	SocketMessageTypeSync           SocketMessageType = "sync"
	SocketMessageTypeHeartbeat      SocketMessageType = "heartbeat"
	SocketMessageTypeStatus         SocketMessageType = "status"
	SocketMessageTypeCCInfo         SocketMessageType = "cc_info"
	SocketMessageTypeSessionProject SocketMessageType = "session_project"
	// SocketMessageTypeSessionPullRequests links pull requests opened by
	// `gh pr create` in a Claude Code session to it (fire-and-forget).
	SocketMessageTypeSessionPullRequests SocketMessageType = "session_pull_requests"
	// SocketMessageTypeTrackPre / TrackPost carry a single raw command event the
	// daemon persists to its bolt-backed CommandStore (used when the bolt storage
	// engine is enabled).
	SocketMessageTypeTrackPre  SocketMessageType = "track_pre"
	SocketMessageTypeTrackPost SocketMessageType = "track_post"
	// SocketMessageTypeTrackFlush uploads the pending commands whatever FlushCount says.
	// The daemon posts it to itself (trackFlushTimer); the socket never takes one.
	SocketMessageTypeTrackFlush SocketMessageType = "track_flush"
	// SocketMessageTypeTrackRun carries a finished command, its pre and its post
	// (TrackRunPayload), which `track -p=both` sends once the command ended. One
	// message keeps them in order: the daemon handles each connection on its own
	// goroutine, so a pre and a post sent a moment apart could be handled post first,
	// and a sync in between would skip the post for good. The daemon acknowledges it
	// with {"status":"ok"}; a daemon from before it closes the connection without an
	// answer, and the CLI then sends the two halves.
	SocketMessageTypeTrackRun SocketMessageType = "track_run"
	// SocketMessageTypeListCommands requests the locally buffered commands from
	// the daemon (request/response), used by `shelltime ls` when the bolt store
	// is enabled and the CLI cannot open the daemon-locked DB.
	SocketMessageTypeListCommands SocketMessageType = "list_commands"
	// SocketMessageTypeAgentHook carries one normalized Cursor or Antigravity hook event
	// (agenthook.Event) from hook-ingest. The daemon queues it for AgentHookBatcher and
	// acknowledges it with {"status":"ok"}; without that answer hook-ingest saves the event
	// itself.
	SocketMessageTypeAgentHook SocketMessageType = "agent_hook"
)

// ListCommandsResponse is the daemon's reply to a list_commands request.
type ListCommandsResponse struct {
	Commands []model.ListedCommand `json:"commands"`
}

// TrackEventPayload is the payload for track_pre / track_post messages: a single
// command plus the recording time stamped by the CLI.
type TrackEventPayload struct {
	Command           model.Command `json:"command"`
	RecordingTimeNano int64         `json:"recordingTimeNano"`
}

// TrackRunPayload is the payload of a track_run message: a finished command's pre
// and post, handled in that order.
type TrackRunPayload struct {
	Pre  TrackEventPayload `json:"pre"`
	Post TrackEventPayload `json:"post"`
}

type SessionProjectRequest struct {
	SessionID   string `json:"sessionId"`
	ProjectPath string `json:"projectPath"`
}

type SessionPullRequestsRequest struct {
	SessionID string   `json:"sessionId"`
	URLs      []string `json:"urls"`
}

type CCInfoTimeRange string

const (
	CCInfoTimeRangeToday CCInfoTimeRange = "today"
	CCInfoTimeRangeWeek  CCInfoTimeRange = "week"
	CCInfoTimeRangeMonth CCInfoTimeRange = "month"
)

type CCInfoRequest struct {
	TimeRange         CCInfoTimeRange `json:"timeRange"`
	WorkingDirectory  string          `json:"workingDirectory"`
	ClaudeCodeVersion string          `json:"claudeCodeVersion,omitempty"`
}

type CCInfoResponse struct {
	TotalCostUSD        float64   `json:"totalCostUsd"`
	TotalSessionSeconds int       `json:"totalSessionSeconds"`
	TimeRange           string    `json:"timeRange"`
	CachedAt            time.Time `json:"cachedAt"`
	GitBranch           string    `json:"gitBranch"`
	GitDirty            bool      `json:"gitDirty"`
	FiveHourUtilization *float64  `json:"fiveHourUtilization,omitempty"`
	SevenDayUtilization *float64  `json:"sevenDayUtilization,omitempty"`
	QuotaError          string    `json:"quotaError,omitempty"`
	UserLogin           string    `json:"userLogin,omitempty"`
}

// StatusResponse contains daemon status information
type StatusResponse struct {
	Version   string    `json:"version"`
	StartedAt time.Time `json:"startedAt"`
	Uptime    string    `json:"uptime"`
	GoVersion string    `json:"goVersion"`
	Platform  string    `json:"platform"`
}

type SocketMessage struct {
	Type SocketMessageType `json:"type"`
	// if parse from buffer, it will be the map[any]any
	Payload interface{} `json:"payload"`
}

type SocketHandler struct {
	config   *model.ShellTimeConfig
	listener net.Listener

	channel     *GoChannel
	stopChan    chan struct{}
	stopOnce    sync.Once
	ccInfoTimer *CCInfoTimerService
	// aiCloudOnly drops the commands and heartbeats sent to the socket (model.IsAICloudOnly).
	aiCloudOnly bool
	// configService, when set, is read again for each heartbeat message, so turning code
	// tracking on takes effect without restarting the daemon.
	configService model.ConfigService
	// repos finds the git repository of a session_project message's directory. Nil sends
	// none.
	repos *model.GitRepositoryResolver
	// agentHooks batches the agent_hook messages and sends them.
	agentHooks *AgentHookBatcher
}

func NewSocketHandler(config *model.ShellTimeConfig, ch *GoChannel) *SocketHandler {
	repos := socketRepositoryResolver(*config)
	return &SocketHandler{
		config:      config,
		channel:     ch,
		stopChan:    make(chan struct{}),
		ccInfoTimer: NewCCInfoTimerService(config),
		aiCloudOnly: model.IsAICloudOnly(*config, os.Getenv),
		repos:       repos,
		agentHooks:  NewAgentHookBatcher(*config, repos),
	}
}

// socketRepositoryResolver is nil, so session_project messages name no repository, when
// aiCodeOtel.sendRepository is false.
func socketRepositoryResolver(config model.ShellTimeConfig) *model.GitRepositoryResolver {
	if !config.SendsRepository() {
		return nil
	}
	return model.NewGitRepositoryResolver(repositoryCacheTTL)
}

// SetConfigService makes heartbeat messages check the config on disk instead of the one
// the daemon started with.
func (p *SocketHandler) SetConfigService(cs model.ConfigService) {
	p.configService = cs
	if p.agentHooks != nil {
		p.agentHooks.SetConfigService(cs)
	}
}

// codeTrackingEnabled reports whether editor heartbeats are accepted, from the config on
// disk when a config service is set.
func (p *SocketHandler) codeTrackingEnabled() bool {
	cfg := *p.config
	if p.configService != nil {
		if fresh, err := p.configService.ReadConfigFile(context.Background(), model.WithSkipCache()); err == nil {
			cfg = fresh
		}
	}
	return cfg.CodeTracking != nil && cfg.CodeTracking.Enabled != nil && *cfg.CodeTracking.Enabled
}

func (p *SocketHandler) Start() error {
	// Remove existing socket file if it exists
	if err := os.RemoveAll(p.config.SocketPath); err != nil {
		return err
	}

	// Create Unix domain socket
	listener, err := net.Listen("unix", p.config.SocketPath)
	if err != nil {
		return err
	}
	if err := os.Chmod(p.config.SocketPath, 0777); err != nil {
		slog.Error("Failed to change the socket permission to 0777", slog.String("socketPath", p.config.SocketPath))
		return err
	}
	p.listener = listener

	// Start accepting connections
	go p.acceptConnections()

	slog.Info("Daemon started, listening on: ", slog.String("socketPath", p.config.SocketPath))
	return nil
}

// StartAnthropicUsageSync keeps Claude Code usage synced to the server without statusline activity.
func (p *SocketHandler) StartAnthropicUsageSync() {
	p.ccInfoTimer.StartUsageSync()
}

func (p *SocketHandler) Stop() {
	p.stopAccepting()
	p.shutdownAgentHooks(time.Second)
	p.channel.Close()
	if p.ccInfoTimer != nil {
		p.ccInfoTimer.Stop()
	}
	os.RemoveAll(p.config.SocketPath)
	slog.Info("Daemon stopped")
}

// Shutdown stops taking messages, waits up to timeout for the ones already acknowledged to
// be handled, then stops. Heartbeats still queued are saved for the resync service: the
// editors that sent them no longer have them.
func (p *SocketHandler) Shutdown(timeout time.Duration) {
	p.stopAccepting()
	beginShutdown()
	p.shutdownAgentHooks(min(timeout, agentHookShutdownTimeout))
	if !p.channel.Drain(timeout) {
		// A long handler (a sync to a slow server) holds the heartbeats queued behind it,
		// and closing the channel would drop them
		slog.Warn("Daemon stopped before handling every acknowledged message",
			slog.Duration("timeout", timeout), slog.Int("savedHeartbeatBatches", p.saveQueuedHeartbeats()))
	}
	p.Stop()
}

// saveQueuedHeartbeats saves the heartbeat messages the channel hasn't handled yet for the
// resync service and returns how many it saved. The one being handled may be sent or saved
// by its handler too; the server ignores heartbeat ids it already has.
func (p *SocketHandler) saveQueuedHeartbeats() int {
	saved := 0
	for _, payload := range p.channel.PendingPayloads() {
		var msg struct {
			Type    SocketMessageType `json:"type"`
			Payload json.RawMessage   `json:"payload"`
		}
		if err := json.Unmarshal(payload, &msg); err != nil || msg.Type != SocketMessageTypeHeartbeat {
			continue
		}
		var heartbeats model.HeartbeatPayload
		if err := json.Unmarshal(msg.Payload, &heartbeats); err != nil {
			slog.Error("Failed to parse queued heartbeat payload", slog.Any("err", err))
			continue
		}
		if len(heartbeats.Heartbeats) > 0 && saveHeartbeatsForResync(heartbeats) == nil {
			saved++
		}
	}
	return saved
}

// shutdownAgentHooks sends the queued agent hook events within timeout and saves the rest.
// Only the first call does anything.
func (p *SocketHandler) shutdownAgentHooks(timeout time.Duration) {
	if p.agentHooks == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	p.agentHooks.Shutdown(ctx)
}

func (p *SocketHandler) stopAccepting() {
	p.stopOnce.Do(func() {
		close(p.stopChan)
		if p.listener != nil {
			p.listener.Close()
		}
	})
}

func (p *SocketHandler) acceptConnections() {
	for {
		conn, err := p.listener.Accept()
		if err != nil {
			select {
			case <-p.stopChan:
				return
			default:
			}
			continue
		}
		go p.handleConnection(conn)
	}
}

func (p *SocketHandler) handleConnection(conn net.Conn) {
	defer conn.Close()
	conn.SetDeadline(time.Now().Add(5 * time.Second))
	var msg SocketMessage
	if err := decodeSocketMessage(conn, &msg); err != nil {
		slog.Error("Error decoding message", slog.Any("err", err))
		return
	}

	switch msg.Type {
	case SocketMessageTypeStatus:
		p.handleStatus(conn)
	case SocketMessageTypeSync, SocketMessageTypeTrackPre, SocketMessageTypeTrackPost, SocketMessageTypeTrackRun:
		taken := p.publishCommandMessage(msg)
		if msg.Type == SocketMessageTypeTrackRun {
			// A command it couldn't queue is answered too, so the CLI saves it itself
			// instead of taking the silence for a daemon from before track_run. One it
			// queued stays queued whatever happens to the answer; SendTrackRun takes a
			// read that fails with anything but a closed connection as delivered.
			status := "ok"
			if !taken {
				status = "failed"
			}
			if err := json.NewEncoder(conn).Encode(map[string]string{"status": status}); err != nil {
				slog.Warn("Failed to answer a track_run", slog.String("status", status), slog.Any("err", err))
			}
		}
	case SocketMessageTypeHeartbeat:
		// Only process heartbeat if codeTracking is enabled
		if p.aiCloudOnly || !p.codeTrackingEnabled() {
			slog.Debug("Heartbeat message received but codeTracking is disabled, ignoring", slog.Bool("aiCloudOnly", p.aiCloudOnly))
			encoder := json.NewEncoder(conn)
			encoder.Encode(map[string]string{"status": "disabled"})
			return
		}
		buf, err := json.Marshal(msg)
		if err != nil {
			slog.Error("Error encoding heartbeat message", slog.Any("err", err))
			return
		}

		chMsg := message.NewMessage(watermill.NewUUID(), buf)
		if err := p.channel.Publish(PubSubTopic, chMsg); err != nil {
			// No acknowledgment: the editor keeps the heartbeats and sends them again
			slog.Error("Error publishing heartbeat topic", slog.Any("err", err))
			return
		}

		// Send acknowledgment to client
		encoder := json.NewEncoder(conn)
		encoder.Encode(map[string]string{"status": "ok"})
	case SocketMessageTypeListCommands:
		p.handleListCommands(conn)
	case SocketMessageTypeCCInfo:
		p.handleCCInfo(conn, msg)
	case SocketMessageTypeSessionProject:
		if payload, ok := msg.Payload.(map[string]interface{}); ok {
			sessionID, _ := payload["sessionId"].(string)
			projectPath, _ := payload["projectPath"].(string)
			if sessionID != "" && projectPath != "" {
				go p.sendSessionProject(sessionID, projectPath)
				slog.Debug("session_project update dispatched", slog.String("sessionId", sessionID))
			}
		}
	case SocketMessageTypeSessionPullRequests:
		p.handleSessionPullRequests(msg)
	case SocketMessageTypeAgentHook:
		// Coding agent telemetry, like OTEL: it passes in AI cloud only mode
		p.handleAgentHook(conn, msg)
	default:
		slog.Error("Unknown message type:", slog.String("messageType", string(msg.Type)))
	}
}

// sendSessionProject posts a Claude Code session's working directory, with the repository it
// belongs to, so the server can put the session in that repository's project. The statusline
// sends the directory on every render; the resolver answers repeats from its cache.
func (p *SocketHandler) sendSessionProject(sessionID, projectPath string) {
	ctx := context.Background()
	var repository string
	if p.repos != nil {
		repository = p.repos.Resolve(ctx, projectPath).URL
	}
	if err := model.SendSessionProjectUpdate(ctx, *p.config, sessionID, projectPath, repository); err != nil {
		slog.Debug("session_project update failed", slog.String("sessionId", sessionID), slog.Any("err", err))
	}
}

func (p *SocketHandler) handleSessionPullRequests(msg SocketMessage) {
	buf, err := json.Marshal(msg.Payload)
	if err != nil {
		slog.Error("Error encoding session_pull_requests payload", slog.Any("err", err))
		return
	}
	var req SessionPullRequestsRequest
	if err := json.Unmarshal(buf, &req); err != nil {
		slog.Error("Error decoding session_pull_requests payload", slog.Any("err", err))
		return
	}
	if req.SessionID == "" || len(req.URLs) == 0 {
		return
	}
	go func() {
		if err := model.SendSessionPullRequests(context.Background(), *p.config, req.SessionID, req.URLs); err != nil {
			slog.Warn("Failed to send session pull requests", slog.String("sessionId", req.SessionID), slog.Any("err", err))
			return
		}
		slog.Debug("session_pull_requests sent", slog.String("sessionId", req.SessionID), slog.Int("count", len(req.URLs)))
	}()
}

// publishCommandMessage queues a sync or command message for the processor and reports
// whether the daemon took it. In AI cloud only mode it takes it by dropping it: no command
// is collected, and the sender must not keep it itself either.
func (p *SocketHandler) publishCommandMessage(msg SocketMessage) bool {
	if p.aiCloudOnly {
		slog.Debug("Command message dropped: AI cloud only mode collects no commands", slog.String("messageType", string(msg.Type)))
		return true
	}
	buf, err := json.Marshal(msg)
	if err != nil {
		slog.Error("Error encoding message", slog.String("messageType", string(msg.Type)), slog.Any("err", err))
		return false
	}

	chMsg := message.NewMessage(watermill.NewUUID(), buf)
	if err := p.channel.Publish(PubSubTopic, chMsg); err != nil {
		slog.Error("Error to publish topic", slog.String("messageType", string(msg.Type)), slog.Any("err", err))
		return false
	}
	return true
}

// handleAgentHook queues one hook event and acknowledges it. hook-ingest saves an event the
// daemon didn't acknowledge, so the answer only goes out once the event is queued.
func (p *SocketHandler) handleAgentHook(conn net.Conn, msg SocketMessage) {
	encoder := json.NewEncoder(conn)
	buf, err := json.Marshal(msg.Payload)
	if err != nil {
		slog.Error("Error encoding agent_hook payload", slog.Any("err", err))
		encoder.Encode(map[string]string{"status": "error"})
		return
	}
	var ev agenthook.Event
	if err := json.Unmarshal(buf, &ev); err != nil {
		slog.Error("Error decoding agent_hook payload", slog.Any("err", err))
		encoder.Encode(map[string]string{"status": "error"})
		return
	}
	if p.agentHooks == nil {
		encoder.Encode(map[string]string{"status": "disabled"})
		return
	}
	p.agentHooks.Add(ev)
	encoder.Encode(map[string]string{"status": "ok"})
}

func (p *SocketHandler) handleStatus(conn net.Conn) {
	uptime := time.Since(startedAt)
	response := StatusResponse{
		Version:   version,
		StartedAt: startedAt,
		Uptime:    formatDuration(uptime),
		GoVersion: runtime.Version(),
		Platform:  runtime.GOOS + "/" + runtime.GOARCH,
	}

	encoder := json.NewEncoder(conn)
	if err := encoder.Encode(response); err != nil {
		slog.Error("Error encoding status response", slog.Any("err", err))
	}
}

func (p *SocketHandler) handleListCommands(conn net.Conn) {
	response := ListCommandsResponse{Commands: []model.ListedCommand{}}
	if commandStore != nil {
		commands, err := model.BuildListedCommands(context.Background(), commandStore)
		if err != nil {
			slog.Error("Failed to build listed commands", slog.Any("err", err))
		} else {
			response.Commands = commands
		}
	}

	encoder := json.NewEncoder(conn)
	if err := encoder.Encode(response); err != nil {
		slog.Error("Error encoding list_commands response", slog.Any("err", err))
	}
}

func (p *SocketHandler) handleCCInfo(conn net.Conn, msg SocketMessage) {
	slog.Debug("cc_info socket event received")

	// Parse time range, working directory, and Claude Code version from payload
	timeRange := CCInfoTimeRangeToday
	var workingDir string
	if payload, ok := msg.Payload.(map[string]interface{}); ok {
		if tr, ok := payload["timeRange"].(string); ok {
			timeRange = CCInfoTimeRange(tr)
		}
		if wd, ok := payload["workingDirectory"].(string); ok {
			workingDir = wd
		}
		if v, ok := payload["claudeCodeVersion"].(string); ok {
			p.ccInfoTimer.SetClaudeCodeVersion(v)
		}
	}

	// Get cached cost first (marks range as active), then notify activity (starts timer)
	cache := p.ccInfoTimer.GetCachedCost(timeRange)
	p.ccInfoTimer.NotifyActivity()

	// Get git info (cached to avoid slow worktree.Status() on large repos)
	gitInfo := p.ccInfoTimer.GetCachedGitInfo(workingDir)

	response := CCInfoResponse{
		TotalCostUSD:        cache.TotalCostUSD,
		TotalSessionSeconds: cache.TotalSessionSeconds,
		TimeRange:           string(timeRange),
		CachedAt:            cache.FetchedAt,
		GitBranch:           gitInfo.Branch,
		GitDirty:            gitInfo.Dirty,
		UserLogin:           p.ccInfoTimer.GetCachedUserLogin(),
	}

	// Populate the rate limit windows the account has, otherwise surface error
	if rl := p.ccInfoTimer.GetCachedRateLimit(); rl != nil {
		if rl.FiveHour != nil {
			response.FiveHourUtilization = &rl.FiveHour.Utilization
		}
		if rl.SevenDay != nil {
			response.SevenDayUtilization = &rl.SevenDay.Utilization
		}
	} else {
		response.QuotaError = p.ccInfoTimer.GetCachedRateLimitError()
	}

	encoder := json.NewEncoder(conn)
	if err := encoder.Encode(response); err != nil {
		slog.Error("Error encoding cc_info response", slog.Any("err", err))
	}
}

func formatDuration(d time.Duration) string {
	days := int(d.Hours() / 24)
	hours := int(d.Hours()) % 24
	minutes := int(d.Minutes()) % 60
	seconds := int(d.Seconds()) % 60

	if days > 0 {
		return fmt.Sprintf("%dd %dh %dm %ds", days, hours, minutes, seconds)
	}
	if hours > 0 {
		return fmt.Sprintf("%dh %dm %ds", hours, minutes, seconds)
	}
	if minutes > 0 {
		return fmt.Sprintf("%dm %ds", minutes, seconds)
	}
	return fmt.Sprintf("%ds", seconds)
}
