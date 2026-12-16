package catalog

// Counts separates the implemented surface from the protocol inventory.
// Implemented = Read + Write + Session = Verified + Pending + Rejected.
type Counts struct {
	Total       int `json:"total"`
	Implemented int `json:"implemented"`
	Read        int `json:"read"`
	Write       int `json:"write"`
	Session     int `json:"session"`
	Verified    int `json:"verified"`
	Pending     int `json:"pending"`
	Rejected    int `json:"rejected"`
	Listed      int `json:"listed"`
	Archived    int `json:"archived"`
}

// Summarize counts the supplied rows, for example Summarize(List()).
func Summarize(methods []Method) Counts {
	c := Counts{Total: len(methods)}
	for _, m := range methods {
		if m.Implemented() {
			c.Implemented++
		}
		switch m.Access {
		case AccessRead:
			c.Read++
		case AccessWrite:
			c.Write++
		case AccessSession:
			c.Session++
		}
		switch m.Status {
		case StatusVerified:
			c.Verified++
		case StatusPending:
			c.Pending++
		case StatusRejected:
			c.Rejected++
		case StatusListed:
			c.Listed++
		case StatusArchived:
			c.Archived++
		}
	}
	return c
}
