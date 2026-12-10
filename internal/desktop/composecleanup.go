package desktop

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"
)

const keepComposeNetworks = 7

var legacyComposeProject = regexp.MustCompile("^dp[0-9]+$")
var releaseCleanupLocks sync.Map
var errReleaseComposeCleanup = errors.New("could not complete legacy Compose network cleanup")

func releaseComposeUp(ctx context.Context, run func(...string) ([]byte, error), dockerID string, up []string) error {
	// Use the same Docker environment for inspection, cleanup and Compose up.
	dockerIndex := slices.Index(up, "docker")
	if dockerIndex < 0 {
		return errReleaseComposeCleanup
	}
	env := up[:dockerIndex]
	docker := func(args ...string) ([]byte, error) {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		return run(append(slices.Clone(env), args...)...)
	}
	if err := cleanupReleaseNetworks(docker, dockerID); err != nil {
		return errors.Join(errReleaseComposeCleanup, err)
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	_, err := run(up...)
	return err
}

func cleanupReleaseNetworks(run func(...string) ([]byte, error), dockerID string) error {
	// Multiple target entries can reach the same Docker engine.
	lock, _ := releaseCleanupLocks.LoadOrStore(dockerID, new(sync.Mutex))
	mutex := lock.(*sync.Mutex)
	mutex.Lock()
	defer mutex.Unlock()

	output, err := run("docker", "info", "--format", "{{.ID}}")
	if err != nil || dockerID == "" || strings.TrimSpace(string(output)) != dockerID {
		return errors.New("could not confirm Docker engine for Compose cleanup")
	}
	plan, err := readComposeCleanup(run)
	if err != nil {
		return err
	}
	_, err = executeComposeCleanup(run, plan)
	return err
}

type composeCleanupNetwork struct {
	ID, Name, Project, Key string
	Created                time.Time
	Endpoints              map[string]json.RawMessage
}

type composeCleanupContainer struct {
	ID, Project, State, NetworkMode string
	Networks                        map[string]struct{ NetworkID string }
}

type composeCleanupGroup struct {
	Network    composeCleanupNetwork
	Containers []string
}

type composeCleanupPlan struct {
	Keep, Blocked []string
	Remove        []composeCleanupGroup
}

func planComposeCleanup(networks []composeCleanupNetwork, containers []composeCleanupContainer) composeCleanupPlan {
	candidates := make([]composeCleanupNetwork, 0, len(networks))
	for _, network := range networks {
		if legacyComposeProject.MatchString(network.Project) && network.Key == "isolated" &&
			network.Name == network.Project+"_isolated" && !network.Created.IsZero() {
			candidates = append(candidates, network)
		}
	}
	slices.SortFunc(candidates, func(left, right composeCleanupNetwork) int {
		if order := right.Created.Compare(left.Created); order != 0 {
			return order
		}
		return cmp.Compare(right.Name, left.Name)
	})
	var plan composeCleanupPlan
	for index, network := range candidates {
		if index < keepComposeNetworks {
			plan.Keep = append(plan.Keep, network.Project)
			continue
		}
		group := composeCleanupGroup{Network: network}
		safe := true
		for _, container := range containers {
			attachment, attached := container.Networks[network.Name]
			_, endpoint := network.Endpoints[container.ID]
			if container.Project != network.Project && !attached && !endpoint {
				continue
			}
			// Docker leaves NetworkID empty on a container that has never started.
			matchesNetwork := attachment.NetworkID == network.ID ||
				(container.State == "created" && attachment.NetworkID == "" && container.NetworkMode == network.Name)
			if container.Project != network.Project || container.State != "exited" && container.State != "created" ||
				!attached || !matchesNetwork || len(container.Networks) != 1 {
				safe = false
				break
			}
			group.Containers = append(group.Containers, container.ID)
		}
		for id := range network.Endpoints {
			if !slices.Contains(group.Containers, id) {
				safe = false
			}
		}
		if !safe {
			plan.Blocked = append(plan.Blocked, network.Project)
			continue
		}
		slices.Sort(group.Containers)
		plan.Remove = append(plan.Remove, group)
	}
	return plan
}

func sameComposeCleanupGroup(left, right composeCleanupGroup) bool {
	return left.Network.ID == right.Network.ID && left.Network.Name == right.Network.Name &&
		slices.Equal(left.Containers, right.Containers)
}

func readComposeCleanup(run func(...string) ([]byte, error)) (composeCleanupPlan, error) {
	var networks []composeCleanupNetwork
	var containers []composeCleanupContainer
	networkIDs, err := run("docker", "network", "ls", "--no-trunc", "--filter", "driver=bridge", "--quiet")
	if err != nil {
		return composeCleanupPlan{}, err
	}
	networkFormat := `{"ID":{{json .Id}},"Name":{{json .Name}},"Created":{{json .Created}},"Project":{{json (index .Labels "com.docker.compose.project")}},"Key":{{json (index .Labels "com.docker.compose.network")}},"Endpoints":{{json .Containers}}}`
	for ids := range slices.Chunk(strings.Fields(string(networkIDs)), 100) {
		data, err := run(append([]string{"docker", "network", "inspect", "--format", networkFormat, "--"}, ids...)...)
		if err != nil || !decodeDockerRows(bytes.TrimSpace(data), &networks) {
			return composeCleanupPlan{}, errors.New("could not inspect Docker networks")
		}
	}
	if plan := planComposeCleanup(networks, nil); len(plan.Remove) == 0 && len(plan.Blocked) == 0 {
		return plan, nil
	}
	containerIDs, err := run("docker", "container", "ls", "--all", "--no-trunc", "--quiet")
	if err != nil {
		return composeCleanupPlan{}, err
	}
	containerFormat := `{"ID":{{json .Id}},"Project":{{json (index .Config.Labels "com.docker.compose.project")}},"State":{{json .State.Status}},"NetworkMode":{{json .HostConfig.NetworkMode}},"Networks":{{json .NetworkSettings.Networks}}}`
	for ids := range slices.Chunk(strings.Fields(string(containerIDs)), 100) {
		data, err := run(append([]string{"docker", "container", "inspect", "--format", containerFormat, "--"}, ids...)...)
		if err != nil || !decodeDockerRows(bytes.TrimSpace(data), &containers) {
			return composeCleanupPlan{}, errors.New("could not inspect Docker containers")
		}
	}
	return planComposeCleanup(networks, containers), nil
}

func executeComposeCleanup(run func(...string) ([]byte, error), plan composeCleanupPlan) (int, error) {
	freed := 0
	for _, item := range plan.Remove {
		current, err := readComposeCleanup(run)
		if err != nil || !slices.ContainsFunc(current.Remove, func(group composeCleanupGroup) bool {
			return sameComposeCleanupGroup(group, item)
		}) {
			return freed, errors.New("Compose cleanup candidates changed")
		}
		if len(item.Containers) != 0 {
			if _, err := run(append([]string{"docker", "container", "rm", "--"}, item.Containers...)...); err != nil {
				return freed, err
			}
		}
		if _, err := run("docker", "network", "rm", "--", item.Network.ID); err != nil {
			return freed, err
		}
		freed++
	}
	return freed, nil
}
