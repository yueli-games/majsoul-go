package majsoul

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"strings"
	"time"
)

// The web manifest and the WebGL release are independent. Download them
// concurrently with the client page, joining all work before returning.
// The first failed branch cancels its siblings, never the caller.
func (d connector) resolve(ctx context.Context, cached *Gateway, hash string) (Gateway, error) {
	if cached != nil {
		if err := cached.Validate(); err != nil {
			return Gateway{}, classify(StageConfig, err)
		}
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	var cfg Gateway
	var pkg, resource string
	done := make(chan error, 3)
	go func() {
		var err error
		pkg, err = d.product(ctx)
		done <- err
	}()
	go func() {
		var err error
		cfg, err = d.routingConfig(ctx, cached)
		done <- err
	}()
	go func() {
		var err error
		if hash == "" {
			hash, err = d.dxtBundleHash(ctx)
		}
		if err == nil {
			if cached != nil && cached.BundleHash == hash {
				resource = cached.Resource
			} else {
				start := time.Now()
				var build release
				build, err = d.release(ctx, hash)
				resource = build.version
				err = d.finishVersion(StageResources, 1, start, resource, err)
			}
		}
		done <- err
	}()
	var first error
	for range 3 {
		if err := <-done; err != nil && first == nil {
			first = err
			cancel()
		}
	}
	if first != nil {
		return Gateway{}, first
	}
	cfg.Package, cfg.Resource, cfg.BundleHash = pkg, resource, hash
	if err := cfg.Validate(); err != nil {
		return Gateway{}, classify(StageConfig, err)
	}
	return cfg, nil
}

func (d connector) routingConfig(ctx context.Context, cached *Gateway) (Gateway, error) {
	const base = origin + "/1/"
	var version struct{ Version string }
	start := time.Now()
	err := d.getJSON(ctx, base+"version.json", 16<<10, &version)
	if err == nil && !webVersion.MatchString(version.Version) {
		err = ErrVersion
	}
	if err = d.finishVersion(StageWeb, 1, start, version.Version, err); err != nil {
		return Gateway{}, err
	}
	if cached != nil && cached.Web == version.Version {
		return *cached, nil
	}

	start = time.Now()
	prefix, err := d.configPrefix(ctx, base+"resversion"+version.Version+".json")
	if err = d.finish(StageManifest, 1, start, err); err != nil {
		return Gateway{}, err
	}

	var config struct {
		IP []struct {
			Name     string
			Gateways []struct{ URL string }
		}
	}
	start = time.Now()
	err = d.getJSON(ctx, base+"v"+prefix+"/config.json", 1<<20, &config)
	cfg := Gateway{Web: version.Version}
	if err == nil {
		for _, group := range config.IP {
			if group.Name != "player" {
				continue
			}
			for _, g := range group.Gateways {
				u, e := endpoint(g.URL, "https")
				if e != nil {
					continue
				}
				// Route lookup always replaces the supplied path.
				address := "https://" + u.Hostname()
				switch {
				case cfg.URL == "":
					cfg.URL = address
				case address == cfg.URL || address == cfg.Alternates[0]:
					continue
				case cfg.Alternates[0] == "":
					cfg.Alternates[0] = address
				case cfg.Alternates[1] == "":
					cfg.Alternates[1] = address
				}
			}
		}
		if cfg.URL == "" {
			err = ErrGateway
		}
	}
	if err = d.finish(StageConfig, 1, start, err); err != nil {
		return Gateway{}, err
	}
	return cfg, nil
}

// The manifest lists every game asset. Read only the exact res/config.json
// entry, stop at its object boundary and close the response immediately.
// Never infer a version from a nearby asset, a byte offset or unparsed text.
func (d connector) configPrefix(ctx context.Context, raw string) (string, error) {
	const limit = 16 << 20
	body, err := d.response(ctx, raw, limit)
	if err != nil {
		return "", err
	}
	defer body.Close()
	prefix, err := manifestPrefix(io.LimitReader(body, limit))
	if ctx.Err() != nil {
		return "", ctx.Err()
	}
	var syntax *json.SyntaxError
	var typ *json.UnmarshalTypeError
	switch {
	case err == nil, errors.Is(err, ErrVersion), errors.Is(err, ErrGateway):
		return prefix, err
	case errors.As(err, &syntax), errors.As(err, &typ), errors.Is(err, io.EOF), errors.Is(err, io.ErrUnexpectedEOF):
		return "", ErrGateway
	default:
		return "", transportFailure(ctx, err)
	}
}

func manifestPrefix(r io.Reader) (string, error) {
	dec := json.NewDecoder(r)
	var skip json.RawMessage
	for _, target := range []string{"res", "config.json"} {
		open, err := dec.Token()
		if err != nil {
			return "", err
		}
		if open != json.Delim('{') {
			return "", ErrGateway
		}
		found := false
		for dec.More() {
			key, err := dec.Token()
			if err != nil {
				return "", err
			}
			if key == target {
				found = true
				break
			}
			if err := dec.Decode(&skip); err != nil {
				return "", err
			}
		}
		if !found {
			return "", ErrVersion
		}
	}
	var entry struct{ Prefix string }
	if err := dec.Decode(&entry); err != nil {
		return "", err
	}
	v, ok := strings.CutPrefix(entry.Prefix, "v")
	if !ok || !webVersion.MatchString(v) {
		return "", ErrVersion
	}
	return v, nil
}
