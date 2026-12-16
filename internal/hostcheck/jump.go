package hostcheck

import (
	"context"
	"slices"
	"time"

	"golang.org/x/crypto/ssh"
)

type Jump struct {
	Endpoint    Endpoint
	Fingerprint string
	Auth        ssh.AuthMethod
}

// ConnectThrough runs a separate SSH handshake at each hop and at the target.
// Each proxy, if configured, applies to the first hop only.
func ConnectThrough(ctx context.Context, target Jump, jumps []Jump, route ...Proxy) (*ssh.Client, func(), Status, error) {
	if len(jumps) == 0 {
		return Connect(ctx, target.Endpoint, target.Fingerprint, target.Auth, route...)
	}
	seen := map[Endpoint]bool{target.Endpoint: true}
	for _, jump := range jumps {
		if seen[jump.Endpoint] {
			return nil, nil, JumpUnavailable, nil
		}
		seen[jump.Endpoint] = true
		if jump.Fingerprint == "" {
			return nil, nil, JumpFingerprint, nil
		}
	}
	var client *ssh.Client
	var cleanups []func()
	closeAll := func() {
		for _, cleanup := range slices.Backward(cleanups) {
			cleanup()
		}
	}
	for i, hop := range append(slices.Clone(jumps), target) {
		var closeHop func()
		var status Status
		var err error
		if i == 0 {
			client, closeHop, status, err = Connect(ctx, hop.Endpoint, hop.Fingerprint, hop.Auth, route...)
		} else {
			tunnel, dialErr := client.DialContext(ctx, "tcp", hop.Endpoint.NetworkAddress())
			if dialErr != nil {
				closeAll()
				return nil, nil, JumpUnavailable, nil
			}
			client, closeHop, status, err = connectSSH(ctx, tunnel, hop.Endpoint, hop.Fingerprint, hop.Auth)
		}
		if client == nil {
			closeAll()
			if i == len(jumps) {
				return nil, nil, status, err
			}
			switch {
			case err != nil:
				return nil, nil, JumpFingerprint, nil
			case status == InvalidCredential || status == ProxyCredential:
				return nil, nil, JumpCredential, nil
			default:
				return nil, nil, JumpUnavailable, nil
			}
		}
		cleanups = append(cleanups, closeHop)
	}
	return client, closeAll, Ready, nil
}

func CheckThrough(ctx context.Context, target Jump, jumps []Jump, route ...Proxy) (Result, error) {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	client, disconnect, status, err := ConnectThrough(ctx, target, jumps, route...)
	if client == nil {
		return Result{Status: status}, err
	}
	defer disconnect()
	return InspectDocker(client), nil
}
