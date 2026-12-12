package app

import (
	"slices"
	"testing"
)

func TestResolveECSMultipleRegions(t *testing.T) {
	regions := []string{"us-west-2", "us-east-1"}
	req := ECSTarget{Task: "0123456789abcdef0123456789abcdef"}
	if _, err := ResolveECS(req, &regions); err == nil {
		t.Fatal("ambiguous region accepted")
	}
	req.Cluster = "arn:aws:ecs:us-east-1:123456789012:cluster/web"
	got, err := ResolveECS(req, &regions)
	if err != nil || got.Region != "us-east-1" || got.Cluster != req.Cluster {
		t.Fatalf("cluster ARN did not select region: %+v, %v", got, err)
	}
}

func TestECSQueryRegions(t *testing.T) {
	regions := []string{"us-west-2", "us-east-1"}
	for _, tc := range []struct {
		req  ECSTarget
		want []string
	}{
		{ECSTarget{}, regions},
		{ECSTarget{Region: "ap-northeast-1"}, []string{"ap-northeast-1"}},
		{ECSTarget{Cluster: "arn:aws:ecs:us-east-1:123456789012:cluster/prod"}, []string{"us-east-1"}},
	} {
		q, err := NewECSQuery(tc.req, &regions, "")
		if err != nil || !slices.Equal(q.Regions, tc.want) {
			t.Fatalf("search regions for %+v = %v (%v), want %v", tc.req, q.Regions, err, tc.want)
		}
	}
}
