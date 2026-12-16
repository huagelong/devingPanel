package desktop

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/huagelong/devingPanel/internal/localstate"
)

func TestComposeCleanupKeepsSevenAndSkipsReferencedNetworks(t *testing.T) {
	var networks []composeCleanupNetwork
	for i := range 11 {
		project := fmt.Sprintf("dp%d", i+100)
		networks = append(networks, composeCleanupNetwork{
			ID: project + "ID", Name: project + "_isolated", Project: project, Key: "isolated",
			Created: time.Unix(int64(1100-i), 0),
		})
	}
	networks[10].Project = "unrelated"
	containers := []composeCleanupContainer{
		{ID: "stopped", Project: "dp107", State: "exited", Networks: map[string]struct{ NetworkID string }{"dp107_isolated": {"dp107ID"}}},
		{ID: "running", Project: "dp108", State: "running", Networks: map[string]struct{ NetworkID string }{"dp108_isolated": {"dp108ID"}}},
		{ID: "foreign", Project: "foreign", State: "exited", Networks: map[string]struct{ NetworkID string }{"dp109_isolated": {"dp109ID"}}},
	}
	plan := planComposeCleanup(networks, containers)
	if len(plan.Keep) != 7 || plan.Keep[0] != "dp100" || plan.Keep[6] != "dp106" {
		t.Fatalf("wrong retained projects: %v", plan.Keep)
	}
	if !slices.Equal(plan.Blocked, []string{"dp108", "dp109"}) || len(plan.Remove) != 1 ||
		plan.Remove[0].Network.Project != "dp107" || !slices.Equal(plan.Remove[0].Containers, []string{"stopped"}) {
		t.Fatalf("wrong cleanup candidates: %+v", plan)
	}
}

func TestReleaseComposeUpCleansNetworksBeforeStarting(t *testing.T) {
	var networks []composeCleanupNetwork
	for i := range 9 {
		project := fmt.Sprintf("dp%d", i)
		networks = append(networks, composeCleanupNetwork{
			ID: project + "ID", Name: project + "_isolated", Project: project, Key: "isolated",
			Created: time.Unix(int64(i+1), 0),
		})
	}
	oldContainer := composeCleanupContainer{ID: "old", Project: "dp0", State: "exited",
		Networks: map[string]struct{ NetworkID string }{"dp0_isolated": {"dp0ID"}}}
	env := []string{"env", "-i", "PATH=/usr/local/bin:/usr/bin:/bin", "HOME=/tmp/fixture"}
	up := append(slices.Clone(env), "docker", "compose", "up")
	for _, test := range []struct {
		name, engine string
		failRemoval  bool
		want         []string
	}{
		{name: "success", engine: "expected", want: []string{"dp1ID", "old", "dp0ID", "up"}},
		{name: "wrong engine", engine: "other"},
		{name: "partial cleanup", engine: "expected", failRemoval: true, want: []string{"dp1ID", "old"}},
	} {
		t.Run(test.name, func(t *testing.T) {
			current := slices.Clone(networks)
			hasContainer := true
			var changes []string
			run := func(args ...string) ([]byte, error) {
				if len(args) < len(env)+3 || !slices.Equal(args[:len(env)], env) {
					t.Fatalf("command did not use the Compose environment: %v", args)
				}
				args = args[len(env):]
				switch strings.Join(args[1:3], " ") {
				case "info --format":
					return []byte(test.engine + "\n"), nil
				case "network ls":
					return []byte("network-ids"), nil
				case "network inspect":
					var output strings.Builder
					for _, network := range current {
						row, err := json.Marshal(network)
						if err != nil {
							t.Fatal(err)
						}
						fmt.Fprintln(&output, string(row))
					}
					return []byte(output.String()), nil
				case "container ls":
					if hasContainer {
						return []byte(oldContainer.ID), nil
					}
					return nil, nil
				case "container inspect":
					return json.Marshal(oldContainer)
				case "container rm":
					changes = append(changes, args[len(args)-1])
					hasContainer = false
				case "network rm":
					id := args[len(args)-1]
					if test.failRemoval && id == "dp0ID" {
						return nil, errors.New("network removal failed")
					}
					changes = append(changes, id)
					current = slices.DeleteFunc(current, func(network composeCleanupNetwork) bool { return network.ID == id })
				case "compose up":
					changes = append(changes, "up")
				default:
					t.Fatalf("unexpected command: %v", args)
				}
				return nil, nil
			}
			err := releaseComposeUp(context.Background(), run, "expected", up)
			if !slices.Equal(changes, test.want) {
				t.Fatalf("unexpected command order: %v", changes)
			}
			if test.name == "success" {
				if err != nil || len(current) != keepComposeNetworks {
					t.Fatalf("networks remaining = %d, error = %v", len(current), err)
				}
				return
			}
			if !errors.Is(err, errReleaseComposeCleanup) {
				t.Fatalf("expected cleanup error, got %v", err)
			}
			phase, result := composeUpFailure(context.Background(), err, func() bool {
				t.Fatal("release should not probe service health after cleanup failure")
				return false
			})
			if result != "failed" || !canRetryBatchTarget(localstate.ReleaseTask{Phase: phase, HasMaterials: true}) {
				t.Fatalf("unexpected failure classification: %s, %s", phase, result)
			}
		})
	}
}

func TestComposeCleanupRechecksBeforeRemoving(t *testing.T) {
	var networks []composeCleanupNetwork
	for i := range 8 {
		project := fmt.Sprintf("dp%d", i)
		networks = append(networks, composeCleanupNetwork{
			ID: project + "ID", Name: project + "_isolated", Project: project, Key: "isolated",
			Created: time.Unix(int64(i+1), 0),
		})
	}
	container := composeCleanupContainer{ID: "old", Project: "dp0", State: "exited",
		Networks: map[string]struct{ NetworkID string }{"dp0_isolated": {"dp0ID"}}}
	plan := planComposeCleanup(networks, []composeCleanupContainer{container})
	for _, changed := range []bool{true, false} {
		var removals []string
		run := func(args ...string) ([]byte, error) {
			switch args[1] + " " + args[2] {
			case "network ls":
				return []byte("network-id"), nil
			case "network inspect":
				var data []string
				for _, network := range networks {
					row, _ := json.Marshal(network)
					data = append(data, string(row))
				}
				return []byte(strings.Join(data, "\n")), nil
			case "container ls":
				return []byte("old"), nil
			case "container inspect":
				current := container
				if changed {
					current.State = "running"
				}
				return json.Marshal(current)
			case "container rm", "network rm":
				removals = append(removals, strings.Join(args, " "))
				return nil, nil
			default:
				t.Fatalf("unexpected command: %v", args)
				return nil, nil
			}
		}
		freed, err := executeComposeCleanup(run, plan)
		if changed {
			if err == nil || freed != 0 || len(removals) != 0 {
				t.Fatalf("changed candidate was touched: %v, %v", removals, err)
			}
		} else if err != nil || freed != 1 || !slices.Equal(removals, []string{"docker container rm -- old", "docker network rm -- dp0ID"}) {
			t.Fatalf("unexpected result: %v, %v", removals, err)
		}
	}
}
