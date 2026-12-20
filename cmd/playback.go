package cmd

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"strconv"
	"time"

	"github.com/b1ug/nb1/internal/daemonclient"
	"github.com/b1ug/nb1/internal/playback"
	"github.com/spf13/cobra"
)

func newPlaybackCommand() *cobra.Command {
	options := &sequenceControlFlags{endpoint: daemonclient.DefaultEndpoint, timeout: 10 * time.Second}
	command := &cobra.Command{Use: "playback", Short: "Inspect daemon-wide Playback policy and temporary overrides"}
	command.PersistentFlags().StringVar(&options.endpoint, "endpoint", daemonclient.DefaultEndpoint, "loopback daemon HTTP origin")
	command.PersistentFlags().StringVar(&options.tokenFile, "token-file", "", "private Bearer token file for the loopback API")
	command.PersistentFlags().DurationVar(&options.timeout, "timeout", 10*time.Second, "daemon request limit")

	status := &cobra.Command{Use: "status", Short: "Read the daemon's effective Playback status", Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return options.withClient(cmd, func(ctx context.Context, client *daemonclient.Client) error {
				result, err := client.PlaybackStatus(ctx)
				if err != nil {
					return err
				}
				return printControlJSON(cmd.OutOrStdout(), result)
			})
		}}
	var limits []string
	requests := &cobra.Command{Use: "requests", Short: "Read recent Playback policy decisions", Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			limit := 0
			if len(limits) > 0 {
				parsed, err := strconv.Atoi(limits[0])
				if len(limits) != 1 || err != nil || parsed < 1 || parsed > playback.MaxHistoryLimit {
					return fmt.Errorf("supply --limit once as a decimal integer from 1 to %d", playback.MaxHistoryLimit)
				}
				limit = parsed
			}
			return options.withClient(cmd, func(ctx context.Context, client *daemonclient.Client) error {
				result, err := client.PlaybackRequests(ctx, limit)
				if err != nil {
					return err
				}
				return printControlJSON(cmd.OutOrStdout(), result)
			})
		}}
	requests.Flags().StringArrayVar(&limits, "limit", nil, "maximum row `count`, 1 to 10000 (once, default: configured history limit)")

	override := &cobra.Command{Use: "override", Short: "Temporarily override Playback for every device on the daemon", Args: cobra.NoArgs}
	for _, mode := range []string{"suppress", "permit"} {
		var durations []string
		cmd := &cobra.Command{Use: mode, Short: mode + " Playback temporarily for every device on the daemon", Args: cobra.NoArgs,
			RunE: func(cmd *cobra.Command, _ []string) error {
				if len(durations) != 1 {
					return fmt.Errorf("supply --for exactly once")
				}
				duration, err := time.ParseDuration(durations[0])
				if err != nil || duration <= 0 || duration%time.Millisecond != 0 || duration > 720*time.Hour {
					return fmt.Errorf("--for must be a whole number of milliseconds from 1ms through 720h")
				}
				return options.withClient(cmd, func(ctx context.Context, client *daemonclient.Client) error {
					result, err := client.SetPlaybackOverride(ctx, mode, duration)
					if err != nil {
						return playbackOverrideError(options.endpoint, err)
					}
					return printControlJSON(cmd.OutOrStdout(), result)
				})
			}}
		cmd.Flags().StringArrayVar(&durations, "for", nil, "override `duration` (once, maximum 720h)")
		_ = cmd.MarkFlagRequired("for")
		override.AddCommand(cmd)
	}
	clear := &cobra.Command{Use: "clear", Short: "Remove the temporary Playback override for every device on the daemon", Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return options.withClient(cmd, func(ctx context.Context, client *daemonclient.Client) error {
				result, err := client.ClearPlaybackOverride(ctx)
				if err != nil {
					return playbackOverrideError(options.endpoint, err)
				}
				return printControlJSON(cmd.OutOrStdout(), result)
			})
		}}
	command.PersistentPreRunE = func(cmd *cobra.Command, _ []string) error {
		if cmd.Flags().Changed("device") {
			return fmt.Errorf("playback applies to the entire daemon and does not accept --device or -d")
		}
		// Keep read-only status available for recovery, even in a shell with a preferred device.
		if cmd.Parent() == override && os.Getenv("NB1_DEVICE") != "" {
			return fmt.Errorf("playback overrides affect every device on the daemon. Unset NB1_DEVICE to change the daemon-wide policy")
		}
		return options.configureConnection(cmd)
	}
	override.AddCommand(clear)
	command.AddCommand(status, requests, override)
	return command
}

func playbackOverrideError(endpoint string, err error) error {
	var rejected *daemonclient.Error
	if errors.As(err, &rejected) && (rejected.Status < 500 ||
		(rejected.Status == http.StatusNotImplemented && rejected.Code == "playback_unsupported")) {
		return err
	}
	// Repeating a set restarts the override and can extend a permit.
	return fmt.Errorf("playback override outcome unknown: %w. Before retrying, check nb1 playback --endpoint %s status with the same authentication settings", err, endpoint)
}

func init() { rootCmd.AddCommand(newPlaybackCommand()) }
