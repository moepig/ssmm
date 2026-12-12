package awsapi

import (
	"context"
	"fmt"
	"path"
	"strings"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/ecs"
	"github.com/aws/aws-sdk-go-v2/service/ecs/types"
	"github.com/uncho/ssmm/internal/app"
)

type ECSAPI interface {
	ListClusters(context.Context, *ecs.ListClustersInput, ...func(*ecs.Options)) (*ecs.ListClustersOutput, error)
	ListTasks(context.Context, *ecs.ListTasksInput, ...func(*ecs.Options)) (*ecs.ListTasksOutput, error)
	DescribeTasks(context.Context, *ecs.DescribeTasksInput, ...func(*ecs.Options)) (*ecs.DescribeTasksOutput, error)
}

func ecsPages(ctx context.Context, fetch func(context.Context, *string) (*string, error)) error {
	seen := map[string]bool{}
	var token *string
	for {
		page, cancel := context.WithTimeout(ctx, 30*time.Second)
		next, err := fetch(page, token)
		cancel()
		if err != nil {
			return err
		}
		if aws.ToString(next) == "" {
			return nil
		}
		if seen[*next] {
			return fmt.Errorf("%w: ECS", ErrPaginationTokenRepeated)
		}
		seen[*next] = true
		token = next
	}
}

func ECSContainers(ctx context.Context, client ECSAPI, region string, q app.ECSQuery) ([]app.ECSRow, error) {
	clusters := []string{q.Cluster}
	if q.Cluster == "" {
		clusters = nil
		err := ecsPages(ctx, func(page context.Context, token *string) (*string, error) {
			out, err := client.ListClusters(page, &ecs.ListClustersInput{NextToken: token})
			if err != nil {
				return nil, err
			}
			clusters = append(clusters, out.ClusterArns...)
			return out.NextToken, nil
		})
		if err != nil {
			return nil, fmt.Errorf("list clusters: %w", err)
		}
	}
	var rows []app.ECSRow
	for _, cluster := range clusters {
		err := ecsPages(ctx, func(page context.Context, token *string) (*string, error) {
			in := &ecs.ListTasksInput{Cluster: aws.String(cluster), DesiredStatus: types.DesiredStatusRunning, NextToken: token, MaxResults: aws.Int32(100)}
			if q.Service != "" && q.Cluster != "" {
				in.ServiceName = aws.String(q.Service)
			}
			list, err := client.ListTasks(page, in)
			if err != nil {
				return nil, err
			}
			if len(list.TaskArns) == 0 {
				return list.NextToken, nil
			}
			detail, cancel := context.WithTimeout(ctx, 30*time.Second)
			defer cancel()
			out, err := client.DescribeTasks(detail, &ecs.DescribeTasksInput{Cluster: in.Cluster, Tasks: list.TaskArns})
			if err != nil {
				return nil, err
			}
			for _, f := range out.Failures {
				if aws.ToString(f.Reason) != "MISSING" {
					return nil, fmt.Errorf("describe task %s: %s %s", aws.ToString(f.Arn), aws.ToString(f.Reason), aws.ToString(f.Detail))
				}
			}
			rows = append(rows, taskRows(out.Tasks, region, path.Base(cluster), q)...)
			return list.NextToken, nil
		})
		if err != nil {
			return nil, fmt.Errorf("cluster %s: %w", cluster, err)
		}
	}
	return rows, nil
}

func taskRows(tasks []types.Task, region, cluster string, q app.ECSQuery) []app.ECSRow {
	var rows []app.ECSRow
	for _, task := range tasks {
		if aws.ToString(task.LastStatus) != "RUNNING" || aws.ToString(task.TaskArn) == "" {
			continue
		}
		service, isService := strings.CutPrefix(aws.ToString(task.Group), "service:")
		if !isService {
			service = ""
		}
		if q.Service != "" && q.Service != service {
			continue
		}
		for _, c := range task.Containers {
			name := aws.ToString(c.Name)
			if name == "" || (q.Container != "" && q.Container != name) {
				continue
			}
			dest := app.ECSTarget{Region: region, Cluster: cluster, Task: *task.TaskArn, Container: name}
			rows = append(rows, app.ECSRow{ECSTarget: dest, Service: service, Exec: execStatus(task, c)})
		}
	}
	return rows
}

func execStatus(task types.Task, c types.Container) string {
	if aws.ToString(c.LastStatus) != "RUNNING" {
		return "not running"
	}
	if !task.EnableExecuteCommand {
		return "disabled"
	}
	for _, agent := range c.ManagedAgents {
		if agent.Name == types.ManagedAgentNameExecuteCommandAgent && aws.ToString(agent.LastStatus) == "RUNNING" {
			return app.ECSReady
		}
	}
	return "agent unavailable"
}
