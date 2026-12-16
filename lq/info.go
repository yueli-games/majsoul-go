package lq

// InfoSection describes one part of a Lobby.fetchInfo response without its
// contents. A zero error code alone cannot distinguish success from omission.
type InfoSection struct {
	Name    string // protocol field name, e.g. bag_info
	Present bool   // the server included a message, even if empty
	Code    uint32 // nonzero if the section returned an error
}

// OK reports whether this section arrived without a server error.
func (s InfoSection) OK() bool { return s.Present && s.Code == 0 }

// Sections describes each subresponse in schema order, including omitted
// sections. Check the result of FetchInfo first for a request-level failure.
// A rejected or absent section does not invalidate other returned sections.
// No section contents are copied and no additional requests are made.
func (x *ResFetchInfo) Sections() []InfoSection {
	msg := x.ProtoReflect()
	fields := msg.Descriptor().Fields()
	sections := make([]InfoSection, 0, fields.Len()-1)
	for i := 0; i < fields.Len(); i++ {
		field := fields.Get(i)
		if field.Name() == "error" {
			continue
		}
		section := InfoSection{Name: string(field.Name()), Present: msg.Has(field)}
		if section.Present {
			part := msg.Get(field).Message()
			if detail := part.Descriptor().Fields().ByName("error"); detail != nil && part.Has(detail) {
				section.Code = part.Get(detail).Message().Interface().(*Error).GetCode()
			}
		}
		sections = append(sections, section)
	}
	return sections
}
