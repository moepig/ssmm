package session

import (
	"github.com/uncho/ssmm/internal/app"
	"github.com/uncho/ssmm/internal/execplan"
	"github.com/uncho/ssmm/internal/target"
)

func PlanECS(aws string, profile target.ProfileSelection, t app.ECSTarget, command string) (execplan.ProcessSpec, error) {
	args := []string{"ecs", "execute-command", "--interactive", "--task", t.Task, "--command", command}
	if t.Cluster != "" {
		args = append(args, "--cluster", t.Cluster)
	}
	if t.Container != "" {
		args = append(args, "--container", t.Container)
	}
	if t.Region != "" {
		args = append(args, "--region", t.Region)
	}
	return awsPlan(aws, profile, args, execplan.Foreground)
}
