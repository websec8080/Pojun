package traffic

import (
	"net/http"

	mproxy "github.com/lqqyt2423/go-mitmproxy/proxy"

	"github.com/chu0119/pojun/db"
)

// Observed is one completed recorded exchange handed to observers after commit.
// The recording proxy is task-agnostic (traffic rows carry no task_id; see
// idscan.go), so there is no TaskID here — attribution, if any, is the caller's
// job (host → task scope).
type Observed struct {
	Host              string
	Method            string
	Template          string
	Status            int
	RespHeader        http.Header
	RespBody          []byte
	RespBodyTruncated bool
}

// AddObserver registers a callback invoked for every completed recorded
// response. fn runs on the capture goroutine, after the exchange is committed,
// so it must stay fast and non-blocking (the body is already bounded to
// maxSignatureBody before delivery).
func (t *Traffic) AddObserver(fn func(Observed)) {
	if t == nil || fn == nil {
		return
	}
	t.obMu.Lock()
	t.observers = append(t.observers, fn)
	t.obMu.Unlock()
}

// notifyObservers delivers one exchange to all observers. It snapshots the
// observer list so a callback may safely Add/Remove observers without deadlock.
func (t *Traffic) notifyObservers(f *mproxy.Flow) {
	t.obMu.Lock()
	obs := t.observers
	t.obMu.Unlock()
	if len(obs) == 0 {
		return
	}
	body := f.Response.Body
	truncated := false
	if len(body) > maxSignatureBody {
		body = body[:maxSignatureBody]
		truncated = true
	}
	o := Observed{
		Host:              f.Request.URL.Hostname(),
		Method:            f.Request.Method,
		Template:          db.TemplatePath(f.Request.URL.EscapedPath()),
		Status:            f.Response.StatusCode,
		RespHeader:        f.Response.Header,
		RespBody:          body,
		RespBodyTruncated: truncated,
	}
	for _, fn := range obs {
		fn(o)
	}
}
