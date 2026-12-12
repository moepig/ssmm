package cli

import (
	"fmt"
	"strings"

	"github.com/spf13/cobra"
	"github.com/uncho/ssmm/internal/app"
	"github.com/uncho/ssmm/internal/execplan"
	"github.com/uncho/ssmm/internal/session"
)

func (c *CLI) ecsCommand() *cobra.Command {
	var dest app.ECSTarget
	var command string
	cmd := &cobra.Command{
		Use: "ecs [TASK]", Short: "open an interactive ECS Exec session by task ID or ARN",
		Example: "  ssmm ecs TASK_ID --cluster prod --container web -r ap-northeast-1",
		Args:    cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			req := dest
			if len(args) == 1 {
				if cmd.Flags().Changed("task") {
					return exitError(2, "specify TASK or --task, not both")
				}
				req.Task = args[0]
			}
			if req.Task == "" {
				return exitError(2, "an ECS task ID or ARN is required")
			}
			if strings.TrimSpace(command) == "" || strings.HasPrefix(command, "file://") || strings.HasPrefix(command, "fileb://") {
				return exitError(2, "provide a non-empty inline --command")
			}
			req.Region, _ = cmd.Flags().GetString("region")
			selected := c.ssmmProfile(cmd)
			settings, err := c.deps.Service.ReadSettings(cmd.Context(), selected)
			if err != nil {
				return exitError(2, "%v", err)
			}
			resolved, err := app.ResolveECS(req, settings.Profile(selected.Name).Regions)
			if err != nil {
				return exitError(2, "%v", err)
			}
			profile := settings.AWSSelection(selected.Name, c.awsProfile(cmd))
			if c.deps.Service.Profiles == nil || c.deps.Runner == nil {
				return fmt.Errorf("session dependencies are incomplete")
			}
			if err := c.deps.Service.Profiles.Validate(cmd.Context(), profile); err != nil {
				return err
			}
			if err := session.CheckDependencies(); err != nil {
				return err
			}
			spec, err := session.PlanECS(c.deps.AWSExecutable, profile, resolved, command)
			if err != nil {
				return err
			}
			result, err := c.deps.Runner.Run(cmd.Context(), spec, execplan.Streams{Stdin: c.deps.Input, Stdout: c.outputFile(), Stderr: c.errorFile()})
			if err != nil {
				return err
			}
			return processExit(result)
		},
	}
	addProfileRegionFlags(cmd)
	cmd.Flags().StringVar(&dest.Task, "task", "", "task ID or ARN (alternative to TASK)")
	cmd.Flags().StringVar(&dest.Cluster, "cluster", "", "cluster name or ARN (from task ARN or default)")
	cmd.Flags().StringVarP(&dest.Container, "container", "c", "", "container name (required for multi-container tasks)")
	cmd.Flags().StringVar(&command, "command", "/bin/sh", "command to run in the container")
	return cmd
}
