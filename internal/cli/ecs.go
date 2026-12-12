package cli

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"strings"

	"github.com/spf13/cobra"
	"github.com/uncho/ssmm/internal/app"
	"github.com/uncho/ssmm/internal/ecscp"
	"github.com/uncho/ssmm/internal/execplan"
	"github.com/uncho/ssmm/internal/session"
	"github.com/uncho/ssmm/internal/target"
	"github.com/uncho/ssmm/internal/terminal"
	"github.com/uncho/ssmm/internal/tui"
)

type ecsOptions struct {
	dest                             app.ECSTarget
	transfer                         *ecscp.Request
	service, filter, format, command string
}

func (c *CLI) ecsCommand() *cobra.Command {
	cmd := &cobra.Command{Use: "ecs [TASK]", Short: "select an ECS container or connect by task ID or ARN", Args: cobra.MaximumNArgs(1),
		Example: "  ssmm ecs --cluster prod --service web\n  ssmm ecs TASK_ID --cluster prod --container web -r ap-northeast-1"}
	list := &cobra.Command{Use: "list", Short: "list containers in running ECS tasks", Args: cobra.NoArgs}
	cp := &cobra.Command{
		Use: "cp SRC DEST", Short: "copy a file or directory to or from an ECS container",
		Long:    "Prefix the container path with ':'. ECS Exec session logs may include file contents. Existing regular files are replaced.",
		Example: "  ssmm ecs cp ./report.csv :/tmp/report.csv --service api\n  ssmm ecs cp --recursive :/tmp/reports ./reports --task TASK_ID --cluster prod",
		Args:    cobra.ExactArgs(2),
	}
	for _, sub := range []*cobra.Command{cmd, list, cp} {
		var opts ecsOptions
		addProfileRegionFlags(sub)
		flags := sub.Flags()
		flags.StringVar(&opts.dest.Cluster, "cluster", "", "cluster name or ARN (search all clusters by default)")
		flags.StringVarP(&opts.dest.Container, "container", "c", "", "container name")
		flags.StringVar(&opts.service, "service", "", "search by exact service name")
		flags.StringVar(&opts.filter, "filter", "", "case-insensitive partial-match search")
		if sub == list {
			flags.StringVar(&opts.format, "output", defaultListFormat, "output format: table, json, or id")
		} else {
			flags.StringVar(&opts.dest.Task, "task", "", "task ID or ARN (alternative to TASK)")
			if sub == cp {
				var recursive bool
				flags.BoolVar(&recursive, "recursive", false, "transfer a directory tree")
				sub.RunE = func(cmd *cobra.Command, args []string) error {
					request, err := ecscp.Parse(args[0], args[1], recursive)
					if err != nil {
						return exitError(2, "%v", err)
					}
					opts.transfer = &request
					return c.runECS(cmd, nil, opts, false)
				}
				continue
			}
			flags.StringVar(&opts.command, "command", "/bin/sh", "command to run in the container")
		}
		sub.RunE = func(cmd *cobra.Command, args []string) error { return c.runECS(cmd, args, opts, cmd == list) }
	}
	cmd.AddCommand(list, cp)
	return cmd
}

func (c *CLI) runECS(cmd *cobra.Command, args []string, o ecsOptions, list bool) error {
	req := o.dest
	if len(args) == 1 {
		if cmd.Flags().Changed("task") {
			return exitError(2, "specify TASK or --task, not both")
		}
		req.Task = args[0]
	}
	if req.Task == "" && (len(args) > 0 || cmd.Flags().Changed("task")) {
		return exitError(2, "empty ECS task")
	}
	if req.Task != "" && (o.filter != "" || o.service != "") {
		return exitError(2, "--filter and --service require a task search")
	}
	if !list && o.transfer == nil && (strings.TrimSpace(o.command) == "" || strings.HasPrefix(o.command, "file://") || strings.HasPrefix(o.command, "fileb://")) {
		return exitError(2, "provide a non-empty inline --command")
	}
	if list && o.format != "table" && o.format != "json" && o.format != "id" {
		return exitError(2, "unsupported output format %q", o.format)
	}
	req.Region, _ = cmd.Flags().GetString("region")
	selected := c.ssmmProfile(cmd)
	ctx := cmd.Context()
	settings, err := c.deps.Service.ReadSettings(ctx, selected)
	if err != nil {
		return exitError(2, "%v", err)
	}
	regions := settings.Profile(selected.Name).Regions
	profile := settings.AWSSelection(selected.Name, c.awsProfile(cmd))
	if req.Task == "" {
		q, err := app.NewECSQuery(req, regions, o.service)
		if err != nil {
			return exitError(2, "%v", err)
		}
		if c.deps.ECS == nil {
			return fmt.Errorf("ECS search is unavailable")
		}
		search := func(ctx context.Context) ([]app.ECSRow, error) { return c.deps.ECS.SearchECS(ctx, profile, q) }
		if list {
			rows, err := search(ctx)
			if err != nil {
				return err
			}
			return printECS(c.deps.Output, app.FilterECS(rows, o.filter), o.format)
		}
		req, err = chooseECS(ctx, o.filter, search)
		if err != nil {
			return err
		}
	}
	resolved, err := app.ResolveECS(req, regions)
	if err != nil {
		return exitError(2, "%v", err)
	}
	return c.connectECS(ctx, profile, resolved, o)
}

func chooseECS(ctx context.Context, filter string, search func(context.Context) ([]app.ECSRow, error)) (app.ECSTarget, error) {
	if tty, err := terminal.Open(); err == nil {
		defer tty.Close()
		result, err := tui.SelectECS(ctx, tty.File, filter, search)
		if err != nil {
			return app.ECSTarget{}, err
		}
		if result == nil {
			return app.ECSTarget{}, exitError(130, "selection canceled")
		}
		return *result, nil
	}
	rows, err := search(ctx)
	if err != nil {
		return app.ECSTarget{}, err
	}
	return uniqueECS(app.FilterECS(rows, filter))
}

func uniqueECS(rows []app.ECSRow) (app.ECSTarget, error) {
	if len(rows) != 1 {
		return app.ECSTarget{}, fmt.Errorf("%d ECS containers match; use ssmm ecs list and narrow the search", len(rows))
	}
	if rows[0].Exec != app.ECSReady {
		return app.ECSTarget{}, fmt.Errorf("ECS Exec is unavailable: %s", rows[0].Exec)
	}
	return rows[0].ECSTarget, nil
}

func printECS(w io.Writer, rows []app.ECSRow, format string) error {
	switch format {
	case "json":
		return json.NewEncoder(w).Encode(rows)
	case "id":
		seen := map[string]bool{}
		for _, r := range rows {
			if seen[r.Task] {
				continue
			}
			seen[r.Task] = true
			if _, err := fmt.Fprintln(w, r.TaskID()); err != nil {
				return err
			}
		}
		return nil
	default:
		_, err := io.WriteString(w, tui.ECSTable(rows, 0, -1))
		return err
	}
}

func (c *CLI) connectECS(ctx context.Context, profile target.ProfileSelection, resolved app.ECSTarget, o ecsOptions) error {
	if c.deps.Service.Profiles == nil || c.deps.Runner == nil {
		return fmt.Errorf("session dependencies are incomplete")
	}
	if err := c.deps.Service.Profiles.Validate(ctx, profile); err != nil {
		return err
	}
	if err := session.CheckDependencies(); err != nil {
		return err
	}
	if o.transfer != nil {
		transfer := ecscp.Transfer{Runner: c.deps.Runner, AWS: c.deps.AWSExecutable, Profile: profile, Target: resolved, Progress: c.deps.Error}
		return transfer.Copy(ctx, *o.transfer)
	}
	spec, err := session.PlanECS(c.deps.AWSExecutable, profile, resolved, o.command)
	if err != nil {
		return err
	}
	result, err := c.deps.Runner.Run(ctx, spec, execplan.Streams{Stdin: c.deps.Input, Stdout: c.outputFile(), Stderr: c.errorFile()})
	if err != nil {
		return err
	}
	return processExit(result)
}
