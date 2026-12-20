package cmd

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/b1ug/nb1/internal/daemonclient"
	"github.com/b1ug/nb1/internal/playback"
	"github.com/spf13/cobra"
)

func newPlaybackCommand() *cobra.Command {
	options := &sequenceControlFlags{endpoint: daemonclient.DefaultEndpoint, timeout: 10 * time.Second}
	command := &cobra.Command{Use: "playback", Short: "Inspect daemon Playback policy and temporary overrides"}
	command.PersistentFlags().StringVar(&options.endpoint, "endpoint", daemonclient.DefaultEndpoint, "loopback daemon HTTP origin")
	command.PersistentFlags().StringVar(&options.tokenFile, "token-file", "", "private Bearer token file for the loopback API")
	command.PersistentFlags().DurationVar(&options.timeout, "timeout", 10*time.Second, "daemon request limit")
	command.PersistentPreRunE = func(cmd *cobra.Command, _ []string) error { return options.configureConnection(cmd) }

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
	requests := &cobra.Command{Use: "requests", Short: "Read recent Playback policy decisions", Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			limit, _ := cmd.Flags().GetInt("limit")
			if cmd.Flags().Changed("limit") && (limit < 1 || limit > playback.MaxHistoryLimit) {
				return fmt.Errorf("--limit must be between 1 and %d", playback.MaxHistoryLimit)
			}
			return options.withClient(cmd, func(ctx context.Context, client *daemonclient.Client) error {
				result, err := client.PlaybackRequests(ctx, limit)
				if err != nil {
					return err
				}
				return printControlJSON(cmd.OutOrStdout(), result)
			})
		}}
	requests.Flags().Int("limit", 0, "maximum rows to return, 1 to 10000 (default: configured history limit)")

	override := &cobra.Command{Use: "override", Short: "Temporarily override the configured Playback policy", Args: cobra.NoArgs}
	for _, mode := range []string{"suppress", "permit"} {
		mode := mode
		cmd := &cobra.Command{Use: mode, Short: mode + " Playback temporarily", Args: cobra.NoArgs,
			RunE: func(cmd *cobra.Command, _ []string) error {
				duration, _ := cmd.Flags().GetDuration("for")
				if !cmd.Flags().Changed("for") || duration <= 0 || duration%time.Millisecond != 0 || duration > 720*time.Hour {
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
		cmd.Flags().Duration("for", 0, "override duration (maximum 720h)")
		_ = cmd.MarkFlagRequired("for")
		override.AddCommand(cmd)
	}
	clear := &cobra.Command{Use: "clear", Short: "Remove the temporary Playback override", Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return options.withClient(cmd, func(ctx context.Context, client *daemonclient.Client) error {
				result, err := client.ClearPlaybackOverride(ctx)
				if err != nil {
					return playbackOverrideError(options.endpoint, err)
				}
				return printControlJSON(cmd.OutOrStdout(), result)
			})
		}}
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
