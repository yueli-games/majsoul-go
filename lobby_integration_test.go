package majsoul

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/yueli-games/majsoul-go/catalog"
	"github.com/yueli-games/majsoul-go/internal/wire"
	"github.com/yueli-games/majsoul-go/lobby"
	"github.com/yueli-games/majsoul-go/lq"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/reflect/protoregistry"
)

// Build fixtures from message descriptors, independently of the Go methods.
// Exercise populated nested fields, packed numbers, negative scores and flags.
func populate(t *testing.T, m protoreflect.Message, depth int) {
	t.Helper()
	if depth > 8 {
		return
	}
	fields := m.Descriptor().Fields()
	for i := 0; i < fields.Len(); i++ {
		f := fields.Get(i)
		if f.Name() == "error" {
			continue
		}
		var val protoreflect.Value
		n := uint32(f.Number() + 7)
		switch f.Kind() {
		case protoreflect.MessageKind:
			if f.IsList() {
				populate(t, m.Mutable(f).List().AppendMutable().Message(), depth+1)
			} else {
				populate(t, m.Mutable(f).Message(), depth+1)
			}
			continue
		case protoreflect.Uint32Kind:
			val = protoreflect.ValueOfUint32(n)
		case protoreflect.Uint64Kind:
			val = protoreflect.ValueOfUint64(1<<36 + uint64(n))
		case protoreflect.Int64Kind:
			val = protoreflect.ValueOfInt64(-(1<<40 + int64(n)))
		case protoreflect.Int32Kind:
			val = protoreflect.ValueOfInt32(-int32(n))
		case protoreflect.FloatKind:
			val = protoreflect.ValueOfFloat32(1.25)
		case protoreflect.BoolKind:
			val = protoreflect.ValueOfBool(true)
		case protoreflect.StringKind:
			val = protoreflect.ValueOfString("synthetic-" + string(f.Name()))
		case protoreflect.BytesKind:
			val = protoreflect.ValueOfBytes([]byte{1, 2, 3})
		default:
			t.Fatalf("missing fixture for %s", f.FullName())
		}
		if f.IsList() {
			m.Mutable(f).List().Append(val)
		} else {
			m.Set(f, val)
		}
	}
}

func newMessage(t *testing.T, name string) proto.Message {
	t.Helper()
	mt, err := protoregistry.GlobalTypes.FindMessageByName(protoreflect.FullName("majsoul.lq." + name))
	if err != nil {
		t.Fatalf("missing type %s", name)
	}
	return mt.New().Interface()
}

type exchangeFixture struct {
	method  catalog.Method
	in, out proto.Message
	packet  []byte
	reject  proto.Message
}

func serviceFixtures(t *testing.T) map[string]exchangeFixture {
	t.Helper()
	cases := make(map[string]exchangeFixture)
	for _, m := range catalog.List() {
		if !strings.HasPrefix(m.GoName, "Queries.") && !strings.HasPrefix(m.GoName, "Actions.") {
			continue
		}
		f := exchangeFixture{method: m, in: newMessage(t, m.Request), out: newMessage(t, m.Response)}
		hasToken := f.out.ProtoReflect().Descriptor().Fields().ByName("token") != nil
		if hasToken != m.ProtectedResponse || hasToken && m.Access != catalog.AccessWrite {
			t.Fatalf("unprotected response or missing grant: %s", m.Name)
		}
		populate(t, f.in.ProtoReflect(), 0)
		populate(t, f.out.ProtoReflect(), 0)
		var err error
		f.packet, err = proto.Marshal(f.in)
		if err != nil {
			t.Fatal(err)
		}
		if ef := f.out.ProtoReflect().Descriptor().Fields().ByName("error"); ef != nil {
			f.reject = newMessage(t, m.Response)
			detail := f.reject.ProtoReflect().Mutable(ef).Message()
			detail.Set(detail.Descriptor().Fields().ByName("code"), protoreflect.ValueOfUint32(102))
		} else if m.Name != catalog.FetchServerMaintenanceInfo {
			t.Fatalf("missing error field on %s", m.Name)
		}
		cases[m.Name] = f
	}
	return cases
}

func (f exchangeFixture) serve(r *request, reject bool) bool {
	if r.method != f.method.Name || !slices.Equal(f.packet, r.body) {
		r.t.Errorf("unexpected request packet for %s", r.method)
	}
	if reject {
		if f.reject == nil {
			// The maintenance RPC has no Error field. Test invalid bytes instead.
			r.send(binary.LittleEndian.AppendUint16([]byte{3}, r.id), "", []byte{0xff})
		} else {
			r.reply(f.reject)
		}
	} else {
		r.reply(f.out)
	}
	return true
}

func (f exchangeFixture) invoke(t *testing.T, ctx context.Context, reads lobby.Queries, writes lobby.Actions) (proto.Message, error) {
	t.Helper()
	path := strings.Split(f.method.GoName, ".")
	if len(path) != 3 || path[1] != f.method.Module {
		t.Fatalf("invalid path for %s", f.method.Name)
	}
	var root reflect.Value
	switch {
	case f.method.Access == catalog.AccessRead && path[0] == "Queries":
		root = reflect.ValueOf(reads)
	case f.method.Access == catalog.AccessWrite && path[0] == "Actions":
		root = reflect.ValueOf(writes)
	default:
		t.Fatalf("invalid access for %s", f.method.Name)
	}
	group := root.FieldByName(path[1])
	if !group.IsValid() {
		t.Fatal("missing module", path[1])
	}
	call := group.MethodByName(path[2])
	if !call.IsValid() {
		t.Fatal("missing public method", f.method.GoName)
	}
	args := []reflect.Value{reflect.ValueOf(ctx)}
	if f.method.Request != "ReqCommon" {
		args = append(args, reflect.ValueOf(f.in))
	}
	result := call.Call(args)
	if !result[1].IsNil() {
		if !result[0].IsNil() {
			t.Fatalf("partial response on error for %s", f.method.Name)
		}
		return nil, result[1].Interface().(error)
	}
	reply := result[0]
	if f.method.ProtectedResponse {
		v := reply.Interface()
		raw, err := json.Marshal(v)
		if err != nil || string(raw) != "{}" || strings.Contains(fmt.Sprintf("%v %+v %#v", v, v, v), "synthetic-") {
			t.Fatalf("private response exposed for %s", f.method.Name)
		}
		reply = reply.MethodByName("Reveal").Call(nil)[0]
	}
	return reply.Interface().(proto.Message), nil
}

func fixtureActions(t *testing.T, c *Client) lobby.Actions {
	t.Helper()
	var names []string
	for _, m := range catalog.List() {
		if m.Access == catalog.AccessWrite {
			names = append(names, m.Name)
		}
	}
	a, err := c.Actions(names...)
	if err != nil {
		t.Fatal(err)
	}
	return a
}

func TestModuleGrantsAndServiceRejections(t *testing.T) {
	cases := serviceFixtures(t)
	g := simulate(t, "", func(r *request) bool {
		failure := &wire.Error{Code: 102}
		switch r.method {
		case catalog.RouteHeartbeat:
			r.reply(&wire.ResHeartbeat{Error: failure})
			return true
		case catalog.LoginBeat, catalog.LobbyHeartbeat, catalog.LoginSuccess:
			r.reply(&wire.ResCommon{Error: failure})
			return true
		case catalog.Logout:
			r.reply(&wire.ResLogout{Error: failure})
			return true
		}
		f, ok := cases[r.method]
		return ok && f.serve(r, true)
	})
	c := g.login(t)
	ctx := t.Context()
	reads := c.Queries()
	for _, names := range [][]string{nil, {"unknown"}, {catalog.Login}, {catalog.FetchAccountInfo}, {catalog.DoDailySignIn, catalog.DoDailySignIn}, {catalog.DoDailySignIn, "Lobby.deleteAccount"}} {
		if _, err := c.Actions(names...); !errors.Is(err, ErrActionDenied) {
			t.Fatal("invalid action grant", names)
		}
	}
	names := []string{catalog.DoDailySignIn}
	sign, err := c.Actions(names...)
	if err != nil {
		t.Fatal(err)
	}
	names[0] = catalog.GainReviveCoin
	coin, err := c.Actions(catalog.GainReviveCoin)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := reads.Records.FetchGameRecord(ctx, nil); !errors.Is(err, lobby.ErrNilRequest) {
		t.Fatal(err)
	}
	if _, err := sign.Inventory.BuyFromZHP(ctx, &lq.ReqBuyFromZHP{}); !errors.Is(err, ErrActionDenied) {
		t.Fatal(err)
	}
	for _, f := range cases {
		if f.method.Access != catalog.AccessWrite {
			continue
		}
		handle := sign
		if f.method.Name == catalog.DoDailySignIn {
			handle = coin
		}
		if _, err := f.invoke(t, ctx, reads, handle); !errors.Is(err, ErrActionDenied) {
			t.Fatalf("%s leaked across handles: %v", f.method.Name, err)
		}
	}
	if len(g.calls()) != 2 {
		t.Fatal("denied actions reached the socket")
	}
	lifecycle := map[string]func(context.Context) error{
		catalog.RouteHeartbeat: func(ctx context.Context) error { return c.RouteHeartbeat(ctx, HeartbeatStats{}) },
		catalog.LoginBeat:      func(ctx context.Context) error { return c.LoginBeat(ctx, "synthetic") },
		catalog.LobbyHeartbeat: func(ctx context.Context) error { return c.LobbyHeartbeat(ctx, 1) },
		catalog.LoginSuccess:   c.ConfirmLogin,
		catalog.Logout:         c.Logout,
	}
	for name, call := range lifecycle {
		var rpc *RPCError
		if err := call(ctx); !errors.As(err, &rpc) || rpc.Method != name || rpc.Code != 102 || c.Err() != nil {
			t.Fatalf("%s: unexpected session rejection %v", name, err)
		}
	}
	all := fixtureActions(t, c)
	for _, f := range cases {
		if f.reject == nil {
			continue
		}
		_, err := f.invoke(t, ctx, reads, all)
		var rpc *RPCError
		if !errors.As(err, &rpc) || rpc.Method != f.method.Name || rpc.Code != 102 {
			t.Fatalf("%s: wrong rejection %v", f.method.Name, err)
		}
	}
	_, err = reads.Server.FetchServerMaintenanceInfo(ctx)
	if !errors.Is(err, ErrProtocol) || !errors.Is(c.Err(), ErrProtocol) {
		t.Fatalf("bad maintenance reply: %v", err)
	}
	if len(g.calls()) != 2+len(lifecycle)+len(cases) {
		t.Fatal("unexpected retries or missing exchanges")
	}
}
