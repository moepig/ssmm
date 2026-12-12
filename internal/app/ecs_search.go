package app

import (
	"context"
	"fmt"
	"path"
	"strings"

	"github.com/uncho/ssmm/internal/target"
)

type ECSQuery struct {
	Regions                     []string
	Cluster, Container, Service string
}

type ECSSource interface {
	SearchECS(context.Context, target.ProfileSelection, ECSQuery) ([]ECSRow, error)
}

func NewECSQuery(req ECSTarget, regions *[]string, service string) (ECSQuery, error) {
	if service != "" && !ecsName.MatchString(service) {
		return ECSQuery{}, fmt.Errorf("invalid ECS service %q", service)
	}
	dest, err := resolveECS(req, nil)
	if err != nil {
		return ECSQuery{}, err
	}
	q := ECSQuery{Cluster: dest.Cluster, Container: dest.Container, Service: service}
	if dest.Region != "" {
		q.Regions = []string{dest.Region}
	} else if regions != nil {
		if len(*regions) == 0 {
			return ECSQuery{}, fmt.Errorf("configured region list is empty")
		}
		for _, r := range *regions {
			if !isCommercialRegion(r) {
				return ECSQuery{}, fmt.Errorf("invalid configured region %q", r)
			}
		}
		q.Regions = *regions
	}
	return q, nil
}

type ECSRow struct {
	ECSTarget
	Service string `json:"service"`
	Exec    string `json:"exec"`
}

const ECSReady = "ready"

func (r ECSRow) TaskID() string { return path.Base(r.Task) }

func FilterECS(rows []ECSRow, filter string) []ECSRow {
	words := strings.Fields(strings.ToLower(filter))
	out := make([]ECSRow, 0, len(rows))
rowsLoop:
	for _, r := range rows {
		if len(words) > 0 {
			fields := strings.ToLower(strings.Join([]string{r.Region, r.Cluster, r.Service, r.Task, r.Container, r.Exec}, " "))
			for _, w := range words {
				if !strings.Contains(fields, w) {
					continue rowsLoop
				}
			}
		}
		out = append(out, r)
	}
	return out
}
