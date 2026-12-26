package majsoul

import (
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/pierrec/lz4/v4"
	"github.com/yueli-games/majsoul-go/catalog"
	"github.com/yueli-games/majsoul-go/internal/wire"
	"github.com/yueli-games/majsoul-go/lq"
	"google.golang.org/protobuf/proto"
)

// Build small UnityFS fixtures from scratch. Tests do not ship game assets.
func fixtureBundle(body []byte) []byte {
	be := binary.BigEndian
	data := make([]byte, 48)
	data = append(data, body...)
	be.PutUint32(data[8:], 22)
	be.PutUint64(data[24:], uint64(len(data)))
	be.PutUint64(data[32:], 48)
	compress := func(b []byte) []byte {
		buf := make([]byte, lz4.CompressBlockBound(len(b)))
		n, e := lz4.CompressBlock(b, buf, nil)
		if e != nil || n <= 0 {
			panic("fixture compression failed")
		}
		return buf[:n]
	}
	block := compress(data)
	index := make([]byte, 16)
	index = be.AppendUint32(index, 1)
	index = be.AppendUint32(index, uint32(len(data)))
	index = be.AppendUint32(index, uint32(len(block)))
	index = be.AppendUint16(index, 3)
	index = be.AppendUint32(index, 1)
	index = be.AppendUint64(index, 0)
	index = be.AppendUint64(index, uint64(len(data)))
	index = be.AppendUint32(index, 4)
	index = append(index, "CAB-test\x00"...)
	header := compress(index)
	b := make([]byte, 48)
	copy(b, "UnityFS\x00\x00\x00\x00\x085.x.x\x000.0.0\x00")
	be.PutUint32(b[32:], uint32(len(header)))
	be.PutUint32(b[36:], uint32(len(index)))
	be.PutUint32(b[40:], 0x243)
	b = append(b, header...)
	for len(b)%16 != 0 {
		b = append(b, 0)
	}
	b = append(b, block...)
	be.PutUint64(b[24:], uint64(len(b)))
	return b
}

func fixtureBundles(scenario, ver string) map[string][]byte {
	var buf []byte
	num := func(v int) { buf = binary.LittleEndian.AppendUint32(buf, uint32(v)) }
	str := func(s string) {
		num(len(s))
		buf = append(buf, s...)
		for len(buf)%4 != 0 {
			buf = append(buf, 0)
		}
	}
	text := func(name, s string) []byte { buf = nil; str(name); str(s); return fixtureBundle(buf) }
	platform := "WebGL"
	if scenario == "wrong-platform" {
		platform = "Android"
	}
	if scenario == "bad-version" {
		ver = "not-a-version"
	}
	version := text("version", fmt.Sprintf(`{"platform":%q,"version":%q}`, platform, ver))
	goods := "same goods"
	if scenario == "goods-change" {
		goods = "changed price"
	}
	shop := text("zhp_goods.lua", goods)
	versionName := "v_abc.majset"
	if scenario == "bad-path" {
		versionName = "../outside.majset"
	}
	buf = nil
	str("BundleInfoSO")
	num(2)
	str(versionName)
	num(len(version))
	str("s@h-$p.majset")
	num(len(shop))
	num(2)
	str(versionAsset)
	num(0)
	str(shopAsset)
	num(1)
	manifest := fixtureBundle(buf)
	if scenario == "short-manifest" {
		manifest = manifest[:len(manifest)-1]
	}
	const base = "/assetbundles/DXT/"
	return map[string][]byte{base + "bundle_info_so.majset": manifest, base + versionName: version, base + "s@h-$p.majset": shop}
}

func (g *fakeGateway) downloads(path string) int {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.public[path]
}

func TestResourceDiscoveryBeforeLogin(t *testing.T) {
	for _, why := range []string{"wrong-platform", "bad-version", "rolling", "bad-path", "short-manifest", "bad-hash"} {
		t.Run(why, func(t *testing.T) {
			g := simulate(t, why, nil)
			c, err := g.connector.login(t.Context(), fixtureCredentials(t), LoginOptions{BeforeLogin: func() error { t.Error("login attempted"); return ErrVersion }})
			if c != nil || err == nil || len(g.calls()) != 0 {
				t.Fatal("invalid release was used")
			}
		})
	}
}

func TestResourceUpdateAndCachedLogin(t *testing.T) {
	ctx := t.Context()
	old := simulate(t, "", nil)
	cfg, err := old.connector.discover(ctx)
	if err != nil {
		t.Fatal(err)
	}
	fresh := func() *fakeGateway {
		return simulate(t, "upgrade", func(r *request) bool {
			if r.method != catalog.Login {
				return false
			}
			var req wire.ReqLogin
			if proto.Unmarshal(r.body, &req) != nil || req.GetClientVersion().GetPackage() != "4.0.65" || req.GetClientVersion().GetResource() != "0.16.877" || req.ClientVersionString != "WebGL_2022-0.16.877" {
				r.reply(&wire.ResLogin{Error: &wire.Error{Code: 151}})
				return true
			}
			r.reply(&wire.ResLogin{AccountId: 42, Account: &wire.Account{AccountId: 42}})
			return true
		})
	}
	g := fresh()
	c, err := g.connector.login(ctx, fixtureCredentials(t), LoginOptions{Gateway: &cfg})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	next := c.Gateway()
	if next == cfg || next.Resource != "0.16.877" || c.Version().ClientString() != "WebGL_2022-0.16.877" {
		t.Fatal("old resource used")
	}
	if err := c.CheckWriteVersion(ctx); !errors.Is(err, ErrWriteVersion) {
		t.Fatal("unknown protocol allowed", err)
	}
	actions, err := c.Actions(catalog.BuyFromZHP)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = actions.Inventory.BuyFromZHP(ctx, &lq.ReqBuyFromZHP{GoodsId: 4, Count: 1}); !errors.Is(err, ErrWriteVersion) {
		t.Fatal("write not refused", err)
	}
	if !slices.Equal(g.calls(), []string{catalog.RequestConnection, catalog.Login}) {
		t.Fatal("unexpected account calls", g.calls())
	}
	const manifest = "/assetbundles/DXT/bundle_info_so.majset"
	if g.downloads(manifest) != 1 {
		t.Fatal("did not reuse public manifest")
	}
	// A cold process with a persisted gateway still checks the fingerprint
	// but a read-only login needs no version bundle when it has not changed.
	other := fresh()
	client, err := other.connector.login(ctx, fixtureCredentials(t), LoginOptions{Gateway: &next})
	if err != nil {
		t.Fatal(err)
	}
	client.Close()
	if other.downloads(manifest) != 0 || other.downloads("/assetbundles/DXT/bundle_hash.txt") != 1 {
		t.Fatal("incorrect persisted cache use")
	}
}

func TestRolloutStopsParkedSessionBeforeSpending(t *testing.T) {
	ctx := t.Context()
	cfg, err := simulate(t, "", nil).connector.discover(ctx)
	if err != nil {
		t.Fatal(err)
	}
	g := simulate(t, "rolling", nil)
	c, err := g.connector.login(ctx, fixtureCredentials(t), LoginOptions{Gateway: &cfg})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	if err = c.CheckWriteVersion(ctx); !errors.Is(err, ErrVersion) || !errors.Is(c.Err(), ErrVersion) {
		t.Fatal("stale connection remained open", err, c.Err())
	}
	if !slices.Equal(g.calls(), []string{catalog.RequestConnection, catalog.Login}) {
		t.Fatal("unexpected write or login retry", g.calls())
	}
}

func TestCachedPackageRefresh(t *testing.T) {
	ctx := t.Context()
	base := simulate(t, "", nil)
	cfg, err := base.connector.discover(ctx)
	if err != nil {
		t.Fatal(err)
	}
	g := simulate(t, "package-only", nil)
	next, err := g.connector.refreshPackage(ctx, cfg)
	if err != nil || next.Package != "4.0.65" || next.Resource != cfg.Resource || next.BundleHash != cfg.BundleHash {
		t.Fatal("package-only update missed", next, err)
	}
	cold := simulate(t, "package-only", nil)
	same, err := cold.connector.refreshPackage(ctx, next)
	if err != nil || same != next || cold.downloads("/assetbundles/DXT/bundle_info_so.majset") != 0 || len(cold.calls()) != 0 {
		t.Fatal("unchanged package should reuse cached metadata", same, err)
	}
}

func TestIndependentShopFingerprint(t *testing.T) {
	var previous string
	for _, scenario := range []string{"", "upgrade", "goods-change"} {
		g := simulate(t, scenario, nil)
		got, err := g.connector.shopHash(t.Context())
		if err != nil || got == "" {
			t.Fatal(err)
		}
		if scenario == "" && got != fmt.Sprintf("%x", sha256.Sum256([]byte("same goods"))) {
			t.Fatal("incorrect table")
		}
		if scenario != "" && (previous == got) != (scenario == "upgrade") {
			t.Fatalf("table change misclassified: %s", scenario)
		}
		previous = got
		again, err := g.connector.shopHash(t.Context())
		if err != nil || again != got || g.downloads("/assetbundles/DXT/s@h-$p.majset") != 1 {
			t.Fatal("shop table cache miss")
		}
	}
}

func TestInvalidResourceCache(t *testing.T) {
	g := Gateway{Package: catalog.PackageVersion, Web: "1.2.3.w", URL: "https://game.maj-soul.com", BundleHash: strings.Repeat("0", 40), Resource: "1.2.3"}
	if g.Validate() != nil {
		t.Fatal("valid entry rejected")
	}
	g.Resource = "1.2.3.w"
	if g.Validate() == nil {
		t.Fatal("routing version accepted as resource")
	}
	g.Resource = "1.2.3"
	g.BundleHash = "invalid"
	if g.Validate() == nil {
		t.Fatal("bad hash accepted")
	}
}
