package cli

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/uncho/ssmm/internal/app"
	"github.com/uncho/ssmm/internal/awsapi"
	"github.com/uncho/ssmm/internal/awsconfig"
)

const ecsTaskARN = "arn:aws:ecs:us-east-1:123456789012:task/prod/abc"

func TestECSList(t *testing.T) {
	t.Setenv("AWS_ACCESS_KEY_ID", "test")
	t.Setenv("AWS_SECRET_ACCESS_KEY", "test")
	t.Setenv("AWS_PROFILE", "")
	t.Setenv("AWS_CONFIG_FILE", t.TempDir()+"/config")
	t.Setenv("AWS_SHARED_CREDENTIALS_FILE", t.TempDir()+"/credentials")
	t.Setenv("AWS_REGION", "us-east-1")
	t.Setenv("PATH", t.TempDir())
	const cluster = "arn:aws:ecs:us-east-1:123456789012:cluster/prod"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Cluster, NextToken, ServiceName, DesiredStatus string
			Tasks                                          []string
		}
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
			t.Error(err)
			w.WriteHeader(400)
			return
		}
		w.Header().Set("Content-Type", "application/x-amz-json-1.1")
		switch r.Header.Get("X-Amz-Target") {
		case "AmazonEC2ContainerServiceV20141113.ListClusters":
			if in.NextToken == "" {
				fmt.Fprint(w, `{"nextToken":"clusters"}`)
				return
			}
			fmt.Fprintf(w, `{"clusterArns":[%q]}`, cluster)
		case "AmazonEC2ContainerServiceV20141113.ListTasks":
			if in.DesiredStatus != "RUNNING" {
				t.Errorf("unexpected status %s", in.DesiredStatus)
			}
			switch in.Cluster {
			case "loop":
				fmt.Fprint(w, `{"nextToken":"repeat"}`)
				return
			case "prod":
				if in.ServiceName != "api" {
					t.Errorf("missing service filter: %+v", in)
				}
			case cluster:
			default:
				t.Errorf("unexpected cluster %q", in.Cluster)
			}
			if in.NextToken == "" {
				fmt.Fprint(w, `{"nextToken":"tasks","taskArns":[]}`)
				return
			}
			fmt.Fprintf(w, `{"taskArns":[%q]}`, ecsTaskARN)
		case "AmazonEC2ContainerServiceV20141113.DescribeTasks":
			if len(in.Tasks) != 1 || in.Tasks[0] != ecsTaskARN {
				t.Errorf("wrong tasks: %v", in.Tasks)
			}
			fmt.Fprintf(w, `{"tasks":[{"taskArn":%q,"group":"service:api","lastStatus":"RUNNING","enableExecuteCommand":true,
			"containers":[{"name":"web","lastStatus":"RUNNING","managedAgents":[{"name":"ExecuteCommandAgent","lastStatus":"RUNNING"}]},
			{"name":"logs","lastStatus":"RUNNING"}]},
			{"taskArn":"ignored","lastStatus":"STOPPED","containers":[{"name":"old"}]}]}`, ecsTaskARN)
		default:
			t.Errorf("unexpected request: %v", r.Header.Get("X-Amz-Target"))
			w.WriteHeader(400)
		}
	}))
	defer server.Close()
	for _, tc := range []struct {
		args []string
		want string
	}{
		{nil, "agent unavailable"},
		{[]string{"--output", "id"}, "abc\n"},
		{[]string{"--cluster", "prod", "--service", "api", "-c", "web", "--filter", "PROD weB", "--output", "json"}, `[{"task_arn":"` + ecsTaskARN + `","cluster":"prod","container":"web","region":"us-east-1","service":"api","exec":"ready"}]` + "\n"},
		{[]string{"--service", "other", "--output", "json"}, "[]\n"},
		{[]string{"--cluster", "loop"}, ""},
	} {
		t.Run(strings.Join(tc.args, " "), func(t *testing.T) {
			var buf bytes.Buffer
			cmd := New(Dependencies{ECS: awsconfig.Factory{Endpoint: server.URL}, Output: &buf})
			cmd.SetArgs(append([]string{"ecs", "list"}, tc.args...))
			err := cmd.Execute()
			if tc.want == "" {
				if !errors.Is(err, awsapi.ErrPaginationTokenRepeated) || buf.Len() != 0 {
					t.Fatalf("expected pagination failure, got %q, %v", buf.String(), err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if tc.args == nil {
				if !strings.Contains(buf.String(), tc.want) || !strings.Contains(buf.String(), "ready") || strings.Contains(buf.String(), "old") {
					t.Fatal(buf.String())
				}
			} else if buf.String() != tc.want {
				t.Fatalf("got %q, want %q", buf.String(), tc.want)
			}
		})
	}
}

func TestUniqueECS(t *testing.T) {
	ready := app.ECSRow{ECSTarget: app.ECSTarget{Task: ecsTaskARN, Container: "web"}, Exec: app.ECSReady}
	disabled := app.ECSRow{Exec: "disabled"}
	for _, rows := range [][]app.ECSRow{nil, {disabled}, {ready, disabled}, {ready, ready}} {
		if _, err := uniqueECS(rows); err == nil {
			t.Fatalf("unexpected automatic selection: %v", rows)
		}
	}
	if got, err := uniqueECS([]app.ECSRow{ready}); err != nil || got != ready.ECSTarget {
		t.Fatalf("got %v, %v", got, err)
	}
}
