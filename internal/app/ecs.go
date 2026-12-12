package app

import (
	"fmt"
	"regexp"
	"strings"

	"github.com/aws/aws-sdk-go-v2/aws/arn"
)

type ECSTarget struct {
	Task      string `json:"task_arn"`
	Cluster   string `json:"cluster"`
	Container string `json:"container"`
	Region    string `json:"region"`
}

var ecsName = regexp.MustCompile(`^[a-zA-Z0-9_][a-zA-Z0-9_-]*$`)

func ResolveECS(t ECSTarget, regions *[]string) (ECSTarget, error) {
	if t.Task == "" {
		return ECSTarget{}, fmt.Errorf("an ECS task ID or ARN is required")
	}
	return resolveECS(t, regions)
}

func resolveECS(t ECSTarget, regions *[]string) (ECSTarget, error) {
	var account, clusterName string
	for _, item := range []struct{ kind, value string }{{"task", t.Task}, {"cluster", t.Cluster}} {
		if item.value == "" {
			continue
		}
		name := item.value
		if strings.HasPrefix(name, "arn:") {
			a, err := arn.Parse(name)
			if err != nil || a.Partition != "aws" || a.Service != "ecs" || a.AccountID == "" || !isCommercialRegion(a.Region) || !strings.HasPrefix(a.Resource, item.kind+"/") {
				return ECSTarget{}, fmt.Errorf("invalid ECS %s ARN %q", item.kind, name)
			}
			if t.Region != "" && t.Region != a.Region {
				return ECSTarget{}, fmt.Errorf("ECS %s ARN conflicts with region %q", item.kind, t.Region)
			}
			if account != "" && account != a.AccountID {
				return ECSTarget{}, fmt.Errorf("ECS task and cluster accounts differ")
			}
			account, t.Region = a.AccountID, a.Region
			name = strings.TrimPrefix(a.Resource, item.kind+"/")
			if item.kind == "task" && strings.Contains(name, "/") {
				clusterName, name, _ = strings.Cut(name, "/")
				if !ecsName.MatchString(clusterName) {
					return ECSTarget{}, fmt.Errorf("invalid cluster in ECS task ARN")
				}
			}
		}
		if !ecsName.MatchString(name) {
			return ECSTarget{}, fmt.Errorf("invalid ECS %s %q", item.kind, name)
		}
		if item.kind == "cluster" && clusterName != "" && name != clusterName {
			return ECSTarget{}, fmt.Errorf("ECS task belongs to cluster %q", clusterName)
		}
	}
	if t.Cluster == "" {
		t.Cluster = clusterName
	}
	if t.Container != "" && !ecsName.MatchString(t.Container) {
		return ECSTarget{}, fmt.Errorf("invalid ECS container %q", t.Container)
	}
	if t.Region == "" && regions != nil {
		if len(*regions) != 1 {
			return ECSTarget{}, fmt.Errorf("specify --region or an ECS ARN to select a single region")
		}
		t.Region = (*regions)[0]
	}
	if t.Region != "" && !isCommercialRegion(t.Region) {
		return ECSTarget{}, fmt.Errorf("invalid ECS region %q", t.Region)
	}
	return t, nil
}
