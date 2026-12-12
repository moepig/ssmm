package awsconfig

import (
	"context"
	"fmt"
	"sort"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/ecs"
	"github.com/uncho/ssmm/internal/app"
	"github.com/uncho/ssmm/internal/awsapi"
	"github.com/uncho/ssmm/internal/target"
)

func (f Factory) SearchECS(ctx context.Context, profile target.ProfileSelection, q app.ECSQuery) ([]app.ECSRow, error) {
	r, err := f.Open(ctx, profile)
	if err != nil {
		return nil, err
	}
	if len(q.Regions) == 0 {
		if r.cfg.Region == "" {
			return nil, fmt.Errorf("specify --region or configure an AWS region for ECS")
		}
		q.Regions = []string{r.cfg.Region}
	}
	unique := make(map[app.ECSTarget]app.ECSRow)
	for _, region := range q.Regions {
		client := ecs.NewFromConfig(r.cfg, func(o *ecs.Options) {
			o.Region = region
			if r.endpoint != "" {
				o.BaseEndpoint = aws.String(r.endpoint)
			}
		})
		rows, err := awsapi.ECSContainers(ctx, client, region, q)
		if err != nil {
			return nil, fmt.Errorf("ECS in %s: %w", region, err)
		}
		for _, row := range rows {
			unique[row.ECSTarget] = row
		}
	}
	rows := make([]app.ECSRow, 0, len(unique))
	for _, row := range unique {
		rows = append(rows, row)
	}
	sort.Slice(rows, func(i, j int) bool {
		a, b := rows[i], rows[j]
		if a.Region != b.Region {
			return a.Region < b.Region
		}
		if a.Cluster != b.Cluster {
			return a.Cluster < b.Cluster
		}
		if a.Service != b.Service {
			return a.Service < b.Service
		}
		if a.Task != b.Task {
			return a.Task < b.Task
		}
		return a.Container < b.Container
	})
	return rows, nil
}
