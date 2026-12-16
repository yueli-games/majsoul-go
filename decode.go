package majsoul

import (
	"math"

	"google.golang.org/protobuf/encoding/protowire"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"
)

// Unknown fields are outside the SDK projection and are discarded. A known
// field with the wrong wire type must not silently become a zero value (e.g.
// an error interpreted as a successful reply, or a missing balance as zero).
func decode(b []byte, dst proto.Message) error {
	if !validFields(b, dst.ProtoReflect().Descriptor(), 0) {
		return ErrProtocol
	}
	opts := proto.UnmarshalOptions{DiscardUnknown: true, RecursionLimit: 32}
	if opts.Unmarshal(b, dst) != nil {
		return ErrProtocol
	}
	return nil
}

func validFields(b []byte, msg protoreflect.MessageDescriptor, depth int) bool {
	if depth > 24 {
		return false
	}
	// Large room rules have more than 64 fields. Index by descriptor position,
	// not by wire number, so sparse tags do not allocate huge bitsets.
	seen := make([]uint64, (msg.Fields().Len()+63)/64)
	for len(b) > 0 {
		num, typ, n := protowire.ConsumeTag(b)
		if n < 0 || !num.IsValid() {
			return false
		}
		b = b[n:]
		f := msg.Fields().ByNumber(num)
		if f == nil {
			if typ == protowire.StartGroupType || typ == protowire.EndGroupType {
				return false
			}
			size := protowire.ConsumeFieldValue(num, typ, b)
			if size < 0 {
				return false
			}
			b = b[size:]
			continue
		}
		if !f.IsList() {
			slot, bit := f.Index()/64, uint64(1)<<(f.Index()%64)
			if seen[slot]&bit != 0 {
				return false
			}
			seen[slot] |= bit
		}
		switch typ {
		case protowire.VarintType:
			value, n := protowire.ConsumeVarint(b)
			if n < 0 || !validVarint(f.Kind(), value) {
				return false
			}
			b = b[n:]
		case protowire.Fixed32Type:
			if f.Kind() != protoreflect.FloatKind || len(b) < 4 {
				return false
			}
			b = b[4:]
		case protowire.BytesType:
			value, n := protowire.ConsumeBytes(b)
			if n < 0 {
				return false
			}
			switch f.Kind() {
			case protoreflect.MessageKind:
				if !validFields(value, f.Message(), depth+1) {
					return false
				}
			case protoreflect.StringKind, protoreflect.BytesKind:
			case protoreflect.Uint32Kind, protoreflect.Int32Kind, protoreflect.Uint64Kind, protoreflect.Int64Kind, protoreflect.BoolKind:
				if !f.IsList() {
					return false
				}
				for len(value) > 0 {
					v, k := protowire.ConsumeVarint(value)
					if k < 0 || !validVarint(f.Kind(), v) {
						return false
					}
					value = value[k:]
				}
			default:
				return false
			}
			b = b[n:]
		default:
			return false
		}
	}
	return true
}

func validVarint(kind protoreflect.Kind, v uint64) bool {
	switch kind {
	case protoreflect.BoolKind:
		return v <= 1
	case protoreflect.Uint32Kind:
		return v <= math.MaxUint32
	case protoreflect.Int32Kind:
		return uint64(int32(v)) == v
	case protoreflect.Uint64Kind, protoreflect.Int64Kind:
		return true
	default:
		return false
	}
}
