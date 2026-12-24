package ipp

import (
	"bufio"
	"bytes"
	"compress/flate"
	"compress/gzip"
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"scx3200/internal/qpdl"
	"scx3200/internal/raster"
)

// Port is where finished printer data goes.
type Port interface {
	// Open waits for nothing: it fails at once when the printer is not there.
	Open(ctx context.Context) (io.WriteCloser, error)
	// Reasons returns IPP printer-state-reasons, or nil when all is well.
	Reasons() []string
}

// Operations.
const (
	opPrintJob      = 0x0002
	opValidateJob   = 0x0004
	opCreateJob     = 0x0005
	opSendDocument  = 0x0006
	opCancelJob     = 0x0008
	opGetJobAttrs   = 0x0009
	opGetJobs       = 0x000a
	opGetPrinter    = 0x000b
	opCancelMyJobs  = 0x0039
	opCloseJob      = 0x003b
	opIdentify      = 0x003c
	stOK            = 0x0000
	stBadRequest    = 0x0400
	stNotPossible   = 0x0404
	stNotFound      = 0x0406
	stBadFormat     = 0x040a
	stBadCompress   = 0x040f
	stInternal      = 0x0500
	stNoSuchOp      = 0x0501
	stVersion       = 0x0503
	jobPending      = 3
	jobHeld         = 4
	jobProcessing   = 5
	jobStopped      = 6
	jobCanceled     = 7
	jobAborted      = 8
	jobDone         = 9
	maxDocumentSize = 4 << 30
)

type job struct {
	id         int
	name, user string
	media      qpdl.Media
	copies     int
	manual     bool
	format     string
	file       string
	state      int
	reason     string
	pages      int
	created    time.Time
	started    time.Time
	finished   time.Time
	cancel     context.CancelFunc
	canceled   bool
}

func (j *job) over() bool { return j.state >= jobCanceled }

// Printer is the IPP printer; it is an http.Handler for /ipp/print.
type Printer struct {
	port    Port
	boot    time.Time
	uuid    string
	retry   time.Duration
	Log     *log.Logger
	tempDir string

	mu     sync.Mutex
	jobs   []*job
	nextID int
	wake   chan struct{}
}

// New starts the print worker.
func New(port Port, uuid, tempDir string, l *log.Logger) *Printer {
	p := &Printer{port: port, boot: time.Now(), uuid: uuid, tempDir: tempDir, Log: l,
		nextID: 1, wake: make(chan struct{}, 1), retry: 3 * time.Second}
	go p.worker()
	return p
}

func (p *Printer) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost || !strings.HasPrefix(r.Header.Get("Content-Type"), "application/ipp") {
		http.Error(w, "IPP only", http.StatusBadRequest)
		return
	}
	br := bufio.NewReaderSize(http.MaxBytesReader(w, r.Body, maxDocumentSize), 1<<16)
	req, err := Decode(br)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	resp := p.handle(req, br, r.Host)
	why := ""
	if a := find(resp.group(tagOperation), "status-message"); a != nil {
		why = string(a.Values[0].Data)
	}
	p.Log.Printf("ipp: op %#04x -> %#04x %s [%s] %s", req.Code, resp.Code, why, req.opString("document-format"), r.UserAgent())
	io.Copy(io.Discard, br)
	w.Header().Set("Content-Type", "application/ipp")
	w.Write(resp.Encode())
}

func (p *Printer) handle(req *Message, body io.Reader, host string) *Message {
	resp := &Message{Major: req.Major, Minor: req.Minor, ID: req.ID, Groups: []Group{{Tag: tagOperation, Attrs: []Attr{
		{"attributes-charset", str(tagCharset, "utf-8")},
		{"attributes-natural-language", str(tagLanguage, "en")},
	}}}}
	fail := func(code uint16, msg string) *Message {
		resp.Code = code
		resp.Groups[0].Attrs = append(resp.Groups[0].Attrs, text("status-message", msg))
		return resp
	}
	if req.Major < 1 || req.Major > 2 {
		resp.Major, resp.Minor = 2, 0
		return fail(stVersion, "use IPP 1.1 or 2.0")
	}
	op := req.group(tagOperation)
	if req.ID == 0 || len(op) < 2 || op[0].Name != "attributes-charset" || op[1].Name != "attributes-natural-language" {
		return fail(stBadRequest, "missing required attributes")
	}
	if cs := req.opString("attributes-charset"); cs != "utf-8" && cs != "us-ascii" {
		return fail(0x040d, "charset not supported")
	}
	if req.opString("printer-uri") == "" && req.opString("job-uri") == "" {
		return fail(stBadRequest, "missing printer-uri")
	}
	base := "ipp://" + host + "/ipp/print"

	switch req.Code {
	case opGetPrinter:
		resp.Groups = append(resp.Groups, Group{tagPrinter, filter(p.attributes(host), requested(req), printerGroups)})
		return resp

	case opValidateJob, opPrintJob, opCreateJob:
		j, code, msg := p.newJob(req)
		if code != stOK {
			return fail(code, msg)
		}
		if req.Code == opValidateJob {
			return resp
		}
		if req.Code == opPrintJob {
			if code, msg := p.receive(j, req, body); code != stOK {
				return fail(code, msg)
			}
		}
		p.mu.Lock()
		j.id = p.nextID
		p.nextID++
		if req.Code == opCreateJob {
			j.state, j.reason = jobHeld, "job-incoming"
		}
		p.jobs = append(p.jobs, j)
		p.trim()
		resp.Groups = append(resp.Groups, Group{tagJob, p.jobAttrs(j, base, true)})
		p.mu.Unlock()
		p.kick()
		return resp

	case opGetJobs:
		p.mu.Lock()
		defer p.mu.Unlock()
		which, mine := req.opString("which-jobs"), find(op, "my-jobs")
		if which != "" && which != "completed" && which != "not-completed" {
			return fail(0x040b, "which-jobs not supported")
		}
		limit := req.opInt("limit")
		want := requested(req)
		if len(want) == 0 {
			want = map[string]bool{"job-id": true, "job-uri": true}
		}
		n := 0
		for i := len(p.jobs) - 1; i >= 0; i-- {
			j := p.jobs[i]
			if j.over() != (which == "completed") || (limit > 0 && n >= limit) {
				continue
			}
			if mine != nil && mine.Values[0].Data[0] == 1 && j.user != req.opString("requesting-user-name") {
				continue
			}
			n++
			resp.Groups = append(resp.Groups, Group{tagJob, filter(p.jobAttrs(j, base, false), want, nil)})
		}
		return resp

	case opCancelMyJobs:
		p.mu.Lock()
		defer p.mu.Unlock()
		for _, j := range p.jobs {
			if !j.over() && j.user == userOf(req) {
				p.cancelLocked(j)
			}
		}
		return resp

	case opIdentify:
		return resp

	case opSendDocument, opCancelJob, opGetJobAttrs, opCloseJob:
		p.mu.Lock()
		j := p.find(req)
		if j == nil {
			p.mu.Unlock()
			return fail(stNotFound, "no such job")
		}
		defer p.mu.Unlock()
		switch req.Code {
		case opGetJobAttrs:
			resp.Groups = append(resp.Groups, Group{tagJob, filter(p.jobAttrs(j, base, false), requested(req), nil)})
		case opCancelJob:
			if j.over() {
				return fail(stNotPossible, "job is already finished")
			}
			p.cancelLocked(j)
		case opCloseJob:
			if j.state == jobHeld && j.file != "" {
				j.state, j.reason = jobPending, "none"
				p.kick()
			} else if j.state == jobHeld {
				j.state, j.reason, j.finished = jobAborted, "aborted-by-system", time.Now()
			}
		case opSendDocument:
			last := find(op, "last-document")
			if last == nil {
				return fail(stBadRequest, "missing last-document")
			}
			if j.state != jobHeld {
				return fail(stNotPossible, "job takes no more documents")
			}
			p.mu.Unlock() // the document may be big
			code, msg := p.receive(j, req, body)
			p.mu.Lock()
			if code != stOK {
				if !j.over() {
					j.state, j.reason, j.finished = jobAborted, "document-format-error", time.Now()
				}
				return fail(code, msg)
			}
			if j.state == jobHeld && last.Values[0].Data[0] == 1 {
				j.state, j.reason = jobPending, "none"
				p.kick()
			}
			resp.Groups = append(resp.Groups, Group{tagJob, p.jobAttrs(j, base, true)})
		}
		return resp
	}
	return fail(stNoSuchOp, "operation not supported")
}

func userOf(req *Message) string {
	if u := req.opString("requesting-user-name"); u != "" {
		return u
	}
	return "anonymous"
}

// newJob reads the job ticket. Values this printer cannot honour fall back to
// its defaults rather than refusing the job.
func (p *Printer) newJob(req *Message) (*job, uint16, string) {
	j := &job{name: req.opString("job-name"), user: userOf(req), media: qpdl.Medias[0], copies: 1,
		state: jobPending, reason: "none", created: time.Now()}
	if j.name == "" {
		j.name = "Untitled"
	}
	if f := req.opString("document-format"); f != "" && !supported(f) {
		return nil, stBadFormat, f + " is not supported"
	}
	if c := req.opString("compression"); c != "" && c != "none" && c != "gzip" && c != "deflate" {
		return nil, stBadCompress, c + " is not supported"
	}
	t := req.group(tagJob)
	if c := attrInt(find(t, "copies")); c >= 1 && c <= 999 {
		j.copies = c
	}
	if a := find(t, "media"); a != nil {
		if m, ok := qpdl.ByName(string(a.Values[0].Data)); ok {
			j.media = m
		}
	}
	if a := find(t, "media-col"); a != nil {
		col := a.Values[0].Col
		if s := find(col, "media-size"); s != nil {
			w, h := attrInt(find(s.Values[0].Col, "x-dimension")), attrInt(find(s.Values[0].Col, "y-dimension"))
			if m, _, ok := qpdl.MatchPoints(float64(w)*72/2540, float64(h)*72/2540); ok {
				j.media = m
			}
		}
		if s := find(col, "media-source"); s != nil {
			j.manual = string(s.Values[0].Data) == "manual"
		}
	}
	return j, stOK, ""
}

func supported(f string) bool {
	switch f {
	case "image/pwg-raster", "image/jpeg", "image/png", "application/octet-stream":
		return true
	}
	return false
}

// receive spools the document to a temporary file.
func (p *Printer) receive(j *job, req *Message, body io.Reader) (uint16, string) {
	if j.file != "" {
		return 0x0509, "one document per job"
	}
	f := req.opString("document-format")
	if f != "" && !supported(f) {
		return stBadFormat, f + " is not supported"
	}
	var err error
	switch req.opString("compression") {
	case "gzip":
		if body, err = gzip.NewReader(body); err != nil {
			return stBadRequest, err.Error()
		}
	case "deflate":
		body = flate.NewReader(body)
	}
	tmp, err := os.CreateTemp(p.tempDir, "scx3200-*.job")
	if err != nil {
		return stInternal, err.Error()
	}
	n, err := io.Copy(tmp, body)
	if e := tmp.Close(); err == nil {
		err = e
	}
	if err == nil && n == 0 {
		err = errors.New("empty document")
	}
	if err != nil {
		os.Remove(tmp.Name())
		return stBadRequest, err.Error()
	}
	p.mu.Lock()
	j.format, j.file = f, tmp.Name()
	p.mu.Unlock()
	return stOK, ""
}

func (p *Printer) find(req *Message) *job {
	id := req.opInt("job-id")
	if u, err := url.Parse(req.opString("job-uri")); id == 0 && err == nil {
		id, _ = strconv.Atoi(u.Path[strings.LastIndexByte(u.Path, '/')+1:])
	}
	for _, j := range p.jobs {
		if j.id == id {
			return j
		}
	}
	return nil
}

func (p *Printer) cancelLocked(j *job) {
	j.canceled = true
	if j.cancel != nil {
		j.cancel() // the worker finishes it
		return
	}
	j.state, j.reason, j.finished = jobCanceled, "job-canceled-by-user", time.Now()
	os.Remove(j.file)
}

// trim forgets old finished jobs.
func (p *Printer) trim() {
	for len(p.jobs) > 100 && p.jobs[0].over() {
		p.jobs = p.jobs[1:]
	}
}

func (p *Printer) kick() {
	select {
	case p.wake <- struct{}{}:
	default:
	}
}

func (p *Printer) worker() {
	for {
		p.mu.Lock()
		var j *job
		for _, c := range p.jobs {
			if c.state == jobPending {
				j = c
				break
			}
		}
		if j == nil {
			p.mu.Unlock()
			<-p.wake
			continue
		}
		ctx, cancel := context.WithCancel(context.Background())
		j.state, j.reason, j.started, j.cancel = jobProcessing, "job-printing", time.Now(), cancel
		p.mu.Unlock()

		err := p.print(ctx, j)
		cancel()
		os.Remove(j.file)
		p.mu.Lock()
		j.finished, j.cancel = time.Now(), nil
		switch {
		case j.canceled:
			j.state, j.reason = jobCanceled, "job-canceled-by-user"
		case err != nil:
			j.state, j.reason = jobAborted, "aborted-by-system"
		default:
			j.state, j.reason = jobDone, "job-completed-successfully"
		}
		p.Log.Printf("job %d %q: %d page(s), state %d, err %v", j.id, j.name, j.pages, j.state, err)
		p.mu.Unlock()
	}
}

func (p *Printer) print(ctx context.Context, j *job) error {
	f, err := os.Open(j.file)
	if err != nil {
		return err
	}
	defer f.Close()
	br := bufio.NewReader(f)
	magic, _ := br.Peek(8)

	var out io.WriteCloser
	var last error
	for { // wait for the printer to be switched on or freed
		if out, err = p.port.Open(ctx); err == nil {
			break
		}
		if last == nil || err.Error() != last.Error() {
			p.Log.Printf("job %d: waiting for the printer: %v", j.id, err)
		}
		last = err
		p.setReason(j, jobStopped, "printer-stopped")
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(p.retry):
		}
	}
	p.setReason(j, jobProcessing, "job-printing")
	w := qpdl.NewWriter(out, qpdl.Job{User: j.user, Title: j.name, Copies: j.copies, Manual: j.manual})
	page := func(b *qpdl.Bitmap) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := w.Page(b); err != nil {
			return err
		}
		p.mu.Lock()
		j.pages++
		p.mu.Unlock()
		return nil
	}
	switch {
	case bytes.HasPrefix(magic, []byte("RaS2")):
		err = raster.ReadPWG(br, j.media, page)
	case bytes.HasPrefix(magic, []byte("\xff\xd8")), bytes.HasPrefix(magic, []byte("\x89PNG")):
		var b *qpdl.Bitmap
		if b, err = raster.ReadImage(br, j.media); err == nil {
			err = page(b)
		}
	default:
		err = fmt.Errorf("unknown document type (starts with %q)", magic)
	}
	if e := w.Close(); err == nil {
		err = e
	}
	if e := out.Close(); err == nil {
		err = e
	}
	return err
}

func (p *Printer) setReason(j *job, state int, reason string) {
	p.mu.Lock()
	j.state, j.reason = state, reason
	p.mu.Unlock()
}

// JobInfo is what the status page shows.
type JobInfo struct {
	ID, Pages int
	Name      string
	State     string // queued, receiving, printing, waiting, cancelled, failed or sent
}

// Recent lists the newest jobs first.
func (p *Printer) Recent(n int) (out []JobInfo) {
	names := map[int]string{jobPending: "queued", jobHeld: "receiving", jobProcessing: "printing",
		jobStopped: "waiting", jobCanceled: "cancelled", jobAborted: "failed", jobDone: "sent"}
	p.mu.Lock()
	defer p.mu.Unlock()
	for i := len(p.jobs) - 1; i >= 0 && len(out) < n; i-- {
		j := p.jobs[i]
		out = append(out, JobInfo{j.id, j.pages, j.name, names[j.state]})
	}
	return
}

func (p *Printer) uptime(t time.Time) int { return max(1, int(t.Sub(p.boot).Seconds())+1) }

func (p *Printer) jobAttrs(j *job, base string, short bool) []Attr {
	out := []Attr{
		integer("job-id", j.id),
		uri("job-uri", fmt.Sprintf("%s/%d", base, j.id)),
		enum("job-state", j.state),
		keyword("job-state-reasons", j.reason),
		text("job-state-message", ""),
	}
	if short {
		return out
	}
	at := func(n string, t time.Time) {
		if t.IsZero() {
			out = append(out, outOfBand("date-"+n, tagNoValue), outOfBand("time-"+n, tagNoValue))
		} else {
			out = append(out, dateTime("date-"+n, t), integer("time-"+n, p.uptime(t)))
		}
	}
	at("at-creation", j.created)
	at("at-processing", j.started)
	at("at-completed", j.finished)
	return append(out,
		name("job-name", j.name),
		name("job-originating-user-name", j.user),
		uri("job-printer-uri", base),
		integer("job-printer-up-time", p.uptime(time.Now())),
		uri("job-uuid", fmt.Sprintf("%s%04x", p.uuid[:len(p.uuid)-4], j.id&0xffff)),
		integer("job-impressions-completed", j.pages*j.copies),
		integer("job-media-sheets-completed", j.pages*j.copies),
		integer("copies", j.copies),
		keyword("media", j.media.PWG),
	)
}

// requested returns nil when everything is wanted.
func requested(req *Message) map[string]bool {
	a := find(req.group(tagOperation), "requested-attributes")
	if a == nil {
		return nil
	}
	m := map[string]bool{}
	for _, v := range a.Values {
		m[string(v.Data)] = true
	}
	return m
}

var printerGroups = func(n string) string {
	if strings.HasPrefix(n, "media-col-database") {
		return "media-col-database"
	}
	for _, s := range []string{"copies", "finishings", "media", "orientation", "output-bin", "print-", "printer-resolution", "sides", "number-up", "multiple-document-handling", "page-ranges"} {
		if strings.HasPrefix(n, s) && (strings.HasSuffix(n, "-default") || strings.HasSuffix(n, "-supported") || strings.HasSuffix(n, "-ready")) {
			return "job-template"
		}
	}
	return "printer-description"
}

// filter keeps what the client asked for. media-col-database is only sent when
// named, as the standard asks.
func filter(all []Attr, want map[string]bool, group func(string) string) (out []Attr) {
	for _, a := range all {
		g := "job-description"
		if group != nil {
			g = group(a.Name)
		}
		switch {
		case want[a.Name],
			g != "media-col-database" && (len(want) == 0 || want["all"] || want[g]):
			out = append(out, a)
		}
	}
	return
}
