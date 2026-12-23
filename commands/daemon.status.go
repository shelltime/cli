package commands

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"os"
	"time"

	"github.com/gookit/color"
	"github.com/malamtime/cli/daemon"
	"github.com/malamtime/cli/model"
	"github.com/urfave/cli/v3"
)

var DaemonStatusCommand = &cli.Command{
	Name:         "status",
	Usage:        "Check the status of the shelltime daemon service",
	Action:       commandDaemonStatus,
	StopOnNthArg: flagsEndAtFirstArg,
}

func commandDaemonStatus(ctx context.Context, c *cli.Command) error {
	cfg, err := configService.ReadConfigFile(ctx)
	socketPath := model.DefaultSocketPath
	if err == nil && cfg.SocketPath != "" {
		socketPath = cfg.SocketPath
	}

	status, latency, connErr := requestDaemonStatus(socketPath, 2*time.Second)
	if status != nil {
		color.Green.Println("✅ Daemon is running")
		printStatusRow("Version", fmt.Sprintf("%s (%s, %s)", status.Version, status.GoVersion, status.Platform))
		printStatusRow("Uptime", fmt.Sprintf("%s (since %s)", status.Uptime, status.StartedAt.Format("2006-01-02 15:04:05")))
		printStatusRow("Socket", fmt.Sprintf("%s (answers in %v)", socketPath, latency.Round(time.Microsecond)))
	} else {
		color.Red.Println("❌ Daemon isn't running")
		if checkSocketFileExists(socketPath) {
			printStatusRow("Socket", fmt.Sprintf("%s (no answer: %v)", socketPath, connErr))
		} else {
			printStatusRow("Socket", socketPath+" (not found)")
		}
	}

	if installer, err := model.NewDaemonInstaller("", "", ""); err == nil {
		if err := installer.Check(); err == nil {
			printStatusRow("Service", "running")
		} else {
			printStatusRow("Service", "not running in the system service manager")
		}
	}

	aiCodeOtel := "disabled"
	if cfg.AICodeOtel != nil && cfg.AICodeOtel.Enabled != nil && *cfg.AICodeOtel.Enabled {
		debugStatus := "off"
		if cfg.AICodeOtel.Debug != nil && *cfg.AICodeOtel.Debug {
			debugStatus = "on"
		}
		aiCodeOtel = fmt.Sprintf("enabled (port %d, debug %s)", cfg.AICodeOtel.GRPCPort, debugStatus)
	}
	printStatusRow("AICodeOtel", aiCodeOtel)

	codeTracking := "disabled"
	if cfg.CodeTracking != nil && cfg.CodeTracking.Enabled != nil && *cfg.CodeTracking.Enabled {
		codeTracking = "enabled"
	}
	printStatusRow("Code tracking", codeTracking)

	if status == nil {
		fmt.Println("\nRun `shelltime daemon install` to start it.")
	}
	return nil
}

// printStatusRow prints one line of the status, its value aligned with the others'.
func printStatusRow(label, value string) {
	fmt.Printf("   %-15s%s\n", label, value)
}

func checkSocketFileExists(socketPath string) bool {
	_, err := os.Stat(socketPath)
	return err == nil
}

func requestDaemonStatus(socketPath string, timeout time.Duration) (*daemon.StatusResponse, time.Duration, error) {
	start := time.Now()
	conn, err := net.DialTimeout("unix", socketPath, timeout)
	if err != nil {
		return nil, 0, err
	}
	defer conn.Close()
	// Bound the whole exchange: a socket file whose owner never answers would otherwise block.
	if err := conn.SetDeadline(start.Add(timeout)); err != nil {
		return nil, 0, err
	}

	// Send status request
	msg := daemon.SocketMessage{
		Type: daemon.SocketMessageTypeStatus,
	}
	encoder := json.NewEncoder(conn)
	if err := encoder.Encode(msg); err != nil {
		return nil, 0, err
	}

	// Read response
	var response daemon.StatusResponse
	decoder := json.NewDecoder(conn)
	if err := decoder.Decode(&response); err != nil {
		return nil, 0, err
	}

	latency := time.Since(start)
	return &response, latency, nil
}
