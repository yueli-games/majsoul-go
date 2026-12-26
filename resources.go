package majsoul

import (
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"regexp"
	"sync"

	"github.com/yueli-games/majsoul-go/catalog"
	"github.com/yueli-games/majsoul-go/internal/webgl"
)

const (
	dxtBase      = origin + "/assetbundles/DXT/"
	versionAsset = "MyAssets/docs_version/version.json"
	shopAsset    = "LuaByte/Lua/Excels/Data/shops/zhp_goods.lua.bytes"
	// Offline review baseline. Never substitute its version for a failed lookup.
	reviewedDXT      = "32f82016b60670b09a3235b659b09626d396858b"
	reviewedProtocol = "4255c84ec428774e156f92ae93339b7725efc29242788d904c8d701e91775a2b"
)

var numericVersion = regexp.MustCompile(`^[0-9]{1,5}\.[0-9]{1,5}\.[0-9]{1,5}$`)

// Only the protocol declarations and the schemas shared by Lobby, Route
// and account notifications determine whether writes can be authorized.
var declarations = []string{"ProtoDeclare", "cli_route_pb", "cli_lobby_pb", "com_struct_pb", "liqi_struct_pb", "notify_lobby_pb", "client_pb", "com_const_pb"}

func schemaPath(name string) string {
	if name == "ProtoDeclare" {
		return "LuaByte/Lua/Net/ProtoDeclare.lua.bytes"
	}
	return "LuaByte/Lua/Protol/" + name + ".lua.bytes"
}

type release struct {
	hash, version string
	files         map[string]webgl.File
}

// This cache never stores accounts or executable material. A live fingerprint
// is required even on a hit. Concurrent callers share the bounded download.
type bundleCache struct {
	mu          sync.Mutex
	current     release
	pending     chan struct{}
	shopKey     string
	shopDigest  string
	protocolKey string
	writes      bool
}

var officialBundles bundleCache

func (c *bundleCache) forget(hash string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.current.hash == hash {
		c.current = release{}
		c.shopKey, c.protocolKey = "", ""
	}
}

func (d connector) release(ctx context.Context, hash string) (release, error) {
	c := d.bundles
	for {
		c.mu.Lock()
		if c.current.hash == hash && hash != "" {
			r := c.current
			c.mu.Unlock()
			return r, nil
		}
		if ch := c.pending; ch != nil {
			c.mu.Unlock()
			select {
			case <-ch:
				continue
			case <-ctx.Done():
				return release{}, ctx.Err()
			}
		}
		ch := make(chan struct{})
		c.pending = ch
		c.mu.Unlock()
		r, err := d.fetchRelease(ctx, hash)
		c.mu.Lock()
		if err == nil {
			c.current = r
		}
		c.pending = nil
		close(ch)
		c.mu.Unlock()
		return r, err
	}
}

func (d connector) loadBundle(ctx context.Context, f webgl.File) ([]byte, error) {
	if f.Size <= 0 || f.Size > webgl.MaxBundle {
		return nil, ErrVersion
	}
	b, err := d.get(ctx, dxtBase+f.Name, int64(f.Size))
	if err != nil {
		return nil, err
	}
	if len(b) != f.Size {
		return nil, ErrVersion
	}
	data, err := webgl.Decode(b)
	if err != nil {
		return nil, ErrVersion
	}
	return data, nil
}

func (d connector) fetchRelease(ctx context.Context, hash string) (release, error) {
	var r release
	b, err := d.get(ctx, dxtBase+"bundle_info_so.majset", webgl.MaxManifest)
	if err != nil {
		return r, fmt.Errorf("WebGL manifest: %w", err)
	}
	data, err := webgl.Decode(b)
	if err != nil {
		return r, ErrVersion
	}
	paths := []string{versionAsset, shopAsset}
	for _, name := range declarations {
		paths = append(paths, schemaPath(name))
	}
	files, err := webgl.Lookup(data, paths)
	if err != nil || files[versionAsset].Size > 512<<10 {
		return r, ErrVersion
	}
	build, err := d.loadBundle(ctx, files[versionAsset])
	if err != nil {
		return r, fmt.Errorf("WebGL version: %w", err)
	}
	raw, err := webgl.Text(build, "version")
	var v struct{ Version, Platform string }
	if err != nil || len(raw) > 1024 || json.Unmarshal(raw, &v) != nil || v.Platform != "WebGL" || !numericVersion.MatchString(v.Version) {
		return r, ErrVersion
	}
	if hash == reviewedDXT && v.Version != catalog.ResourceVersion {
		return r, ErrVersion
	}
	if err = d.sameRelease(ctx, hash); err != nil {
		return r, err
	}
	return release{hash: hash, version: v.Version, files: files}, nil
}

func (d connector) sameRelease(ctx context.Context, want string) error {
	hash, err := d.dxtBundleHash(ctx)
	if err != nil {
		return err
	}
	if hash != want {
		return ErrVersion
	}
	return nil
}

func (d connector) writesAllowed(ctx context.Context, r release) (bool, error) {
	c := d.bundles
	c.mu.Lock()
	hit, ok := c.protocolKey == r.hash, c.writes
	c.mu.Unlock()
	if hit {
		return ok, nil
	}
	ok, err := d.reviewProtocol(ctx, r.files)
	if err != nil {
		return false, err
	}
	if err = d.sameRelease(ctx, r.hash); err != nil {
		return false, err
	}
	c.mu.Lock()
	c.protocolKey, c.writes = r.hash, ok
	c.mu.Unlock()
	return ok, nil
}

func (d connector) reviewProtocol(ctx context.Context, files map[string]webgl.File) (bool, error) {
	digest := sha256.New()
	loaded := map[webgl.File][]byte{}
	for _, name := range declarations {
		f, ok := files[schemaPath(name)]
		if !ok {
			return false, nil
		}
		data, ok := loaded[f]
		if !ok {
			// The reviewed build uses two bundles. Avoid following an unbounded
			// dependency graph if the game's packaging changes.
			if len(loaded) >= 2 {
				return false, nil
			}
			var err error
			data, err = d.loadBundle(ctx, f)
			if err != nil {
				return false, fmt.Errorf("WebGL protocol: %w", err)
			}
			loaded[f] = data
		}
		payload, err := webgl.Text(data, name+".lua")
		if err != nil {
			return false, nil
		}
		digest.Write(binary.LittleEndian.AppendUint32(nil, uint32(len(payload))))
		digest.Write(payload)
	}
	return hex.EncodeToString(digest.Sum(nil)) == reviewedProtocol, nil
}

// DXTShopHash returns the SHA-256 fingerprint of the current zhp_goods
// text asset, independent of unrelated artwork, events and other shop data.
// No account request is made. The application must check its reviewed hash.
func DXTShopHash(ctx context.Context) (string, error) {
	return official().shopHash(ctx)
}

func (d connector) shopHash(ctx context.Context) (string, error) {
	key, err := d.dxtBundleHash(ctx)
	if err != nil {
		return "", err
	}
	r, err := d.release(ctx, key)
	if err != nil {
		return "", err
	}
	shop, ok := r.files[shopAsset]
	if !ok {
		return "", ErrShop
	}
	c := d.bundles
	c.mu.Lock()
	match, value := c.shopKey == r.hash, c.shopDigest
	c.mu.Unlock()
	if match && value != "" {
		return value, nil
	}
	data, err := d.loadBundle(ctx, shop)
	if err != nil {
		return "", err
	}
	raw, err := webgl.Text(data, "zhp_goods.lua")
	if err != nil {
		return "", ErrShop
	}
	if err = d.sameRelease(ctx, key); err != nil {
		return "", err
	}
	sum := sha256.Sum256(raw)
	value = hex.EncodeToString(sum[:])
	c.mu.Lock()
	c.shopKey, c.shopDigest = r.hash, value
	c.mu.Unlock()
	return value, nil
}
