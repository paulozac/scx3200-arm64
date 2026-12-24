// Package escl offers the scanner over eSCL (AirScan), the driverless protocol
// that NAPS2 and other scanning programs understand.
package escl

import (
	"context"
	"crypto/rand"
	"encoding/xml"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"

	"scx3200/internal/scan"
)

// Source runs scans; it allows one at a time.
type Source struct {
	Open func() (scan.Transport, error)
	UUID string
	Log  *log.Logger

	busy sync.Mutex
	mu   sync.Mutex
	info *scan.Info
	jobs map[string]*job
}

type job struct {
	set  settings
	done bool
}

// Info asks the scanner what it can do and remembers the answer.
func (s *Source) Info() (scan.Info, error) {
	s.mu.Lock()
	if s.info != nil {
		defer s.mu.Unlock()
		return *s.info, nil
	}
	s.mu.Unlock()
	s.busy.Lock()
	defer s.busy.Unlock()
	d, err := s.open()
	if err != nil {
		return scan.Info{}, err
	}
	defer d.Close()
	return d.Info, nil
}

func (s *Source) open() (*scan.Scanner, error) {
	t, err := s.Open()
	if err != nil {
		return nil, err
	}
	d, err := scan.Open(t)
	if err != nil {
		t.Close()
		return nil, err
	}
	s.mu.Lock()
	s.info = &d.Info
	s.mu.Unlock()
	return d, nil
}

// Scan runs one scan.
func (s *Source) Scan(ctx context.Context, p scan.Params) (*scan.Image, error) {
	if !s.busy.TryLock() {
		return nil, scan.ErrBusy
	}
	defer s.busy.Unlock()
	d, err := s.open()
	if err != nil {
		return nil, err
	}
	defer d.Close()
	start := time.Now()
	img, err := d.Scan(ctx, p, nil)
	s.Log.Printf("scan: %d dpi, mode %#x, %v, err %v", p.DPI, byte(p.Mode), time.Since(start).Round(time.Millisecond), err)
	return img, err
}

func newUUID() string {
	var b [16]byte
	rand.Read(b[:])
	b[6], b[8] = b[6]&0x0f|0x40, b[8]&0x3f|0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16])
}

const ns = `xmlns:scan="http://schemas.hp.com/imaging/escl/2011/05/03" xmlns:pwg="http://www.pwg.org/schemas/2010/12/sm"`

type settings struct {
	Regions []struct {
		XOffset, YOffset, Width, Height int
		Units                           string `xml:"ContentRegionUnits"`
	} `xml:"ScanRegions>ScanRegion"`
	InputSource string
	ColorMode   string
	XResolution int
	YResolution int
	Format      string `xml:"DocumentFormat"`
	FormatExt   string `xml:"DocumentFormatExt"`
}

var formats = map[string]string{"image/jpeg": "jpeg", "image/png": "png", "application/pdf": "pdf"}

type recorder struct {
	http.ResponseWriter
	code int
}

func (r *recorder) WriteHeader(c int) { r.code = c; r.ResponseWriter.WriteHeader(c) }

func (s *Source) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	path := strings.Trim(strings.TrimPrefix(r.URL.Path, "/eSCL"), "/")
	rec := &recorder{ResponseWriter: w, code: http.StatusOK}
	w = rec
	defer func() { s.Log.Printf("escl: %s %s -> %d %s", r.Method, r.URL.Path, rec.code, r.UserAgent()) }()
	send := func(body string) {
		w.Header().Set("Content-Type", "text/xml")
		io.WriteString(w, `<?xml version="1.0" encoding="UTF-8"?>`+"\n"+body)
	}
	switch {
	case path == "ScannerCapabilities" && r.Method == http.MethodGet:
		info, err := s.Info()
		if err != nil {
			// The model is fixed, so Windows can have its answer while the
			// machine is off; a scan then reports what is wrong.
			s.Log.Print("scanner: ", err)
			info = scan.Known
		}
		send(s.capabilities(info))
	case path == "ScannerStatus" && r.Method == http.MethodGet:
		send(s.status())
	case path == "ScanJobs" && r.Method == http.MethodPost:
		var set settings
		if err := xml.NewDecoder(io.LimitReader(r.Body, 1<<16)).Decode(&set); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		if set.FormatExt != "" {
			set.Format = set.FormatExt
		}
		if set.Format == "" {
			set.Format = "image/jpeg"
		}
		if formats[set.Format] == "" {
			http.Error(w, "format not supported", http.StatusConflict)
			return
		}
		s.mu.Lock()
		if s.jobs == nil {
			s.jobs = map[string]*job{}
		}
		id := newUUID()
		for k := range s.jobs {
			if len(s.jobs) > 20 {
				delete(s.jobs, k)
			}
		}
		s.jobs[id] = &job{set: set}
		s.mu.Unlock()
		w.Header().Set("Location", "http://"+r.Host+"/eSCL/ScanJobs/"+id)
		w.WriteHeader(http.StatusCreated)
	case strings.HasPrefix(path, "ScanJobs/"):
		id, rest, _ := strings.Cut(strings.TrimPrefix(path, "ScanJobs/"), "/")
		s.mu.Lock()
		j := s.jobs[id]
		if j != nil && r.Method == http.MethodDelete {
			delete(s.jobs, id)
		}
		s.mu.Unlock()
		switch {
		case j == nil:
			http.NotFound(w, r)
		case r.Method == http.MethodDelete:
		case rest == "NextDocument" && r.Method == http.MethodGet:
			s.next(w, r, j)
		default:
			http.NotFound(w, r)
		}
	default:
		http.NotFound(w, r)
	}
}

func (s *Source) next(w http.ResponseWriter, r *http.Request, j *job) {
	s.mu.Lock()
	done := j.done
	j.done = true
	s.mu.Unlock()
	if done { // the glass holds one page
		http.NotFound(w, r)
		return
	}
	p := scan.Params{DPI: j.set.XResolution, Mode: scan.Color}
	switch j.set.ColorMode {
	case "Grayscale8":
		p.Mode = scan.Gray
	case "BlackAndWhite1":
		p.Mode = scan.Lineart
	}
	if p.DPI == 0 {
		p.DPI = 300
	}
	if len(j.set.Regions) > 0 { // 1/300 inch
		g := j.set.Regions[0]
		p.X, p.Y, p.W, p.H = g.XOffset*4, g.YOffset*4, g.Width*4, g.Height*4
	}
	img, err := s.Scan(r.Context(), p)
	if err != nil {
		code := http.StatusInternalServerError
		if err == scan.ErrBusy {
			code = http.StatusServiceUnavailable
			s.mu.Lock()
			j.done = false
			s.mu.Unlock()
		}
		http.Error(w, err.Error(), code)
		return
	}
	b, err := img.Encode(formats[j.set.Format])
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", j.set.Format)
	w.Header().Set("Content-Location", r.URL.Path)
	w.Write(b)
}

func (s *Source) status() string {
	state := "Idle"
	if s.busy.TryLock() {
		s.busy.Unlock()
	} else {
		state = "Processing"
	}
	var jobs strings.Builder
	s.mu.Lock()
	for id, j := range s.jobs {
		st, left := "Pending", 1
		if j.done {
			st, left = "Completed", 0
			if state == "Processing" {
				st = "Processing"
			}
		}
		fmt.Fprintf(&jobs, `<scan:JobInfo><pwg:JobUri>/eSCL/ScanJobs/%s</pwg:JobUri><pwg:JobUuid>%s</pwg:JobUuid><scan:Age>0</scan:Age><pwg:ImagesCompleted>%d</pwg:ImagesCompleted><pwg:ImagesToTransfer>%d</pwg:ImagesToTransfer><pwg:JobState>%s</pwg:JobState><pwg:JobStateReasons><pwg:JobStateReason>%s</pwg:JobStateReason></pwg:JobStateReasons></scan:JobInfo>`, id, id, 1-left, left, st, map[string]string{"Pending": "JobScanning", "Processing": "JobScanning", "Completed": "JobCompletedSuccessfully"}[st])
	}
	s.mu.Unlock()
	return `<scan:ScannerStatus ` + ns + `><pwg:Version>2.0</pwg:Version><pwg:State>` + state + `</pwg:State><scan:Jobs>` + jobs.String() + `</scan:Jobs></scan:ScannerStatus>`
}

func (s *Source) capabilities(i scan.Info) string {
	var res strings.Builder
	for _, d := range i.DPIs {
		fmt.Fprintf(&res, "<scan:DiscreteResolution><scan:XResolution>%d</scan:XResolution><scan:YResolution>%d</scan:YResolution></scan:DiscreteResolution>", d, d)
	}
	top := 600
	if n := len(i.DPIs); n > 0 {
		top = i.DPIs[n-1]
	}
	return fmt.Sprintf(`<scan:ScannerCapabilities %[1]s>
<pwg:Version>2.0</pwg:Version>
<pwg:MakeAndModel>Samsung SCX-3200 Series</pwg:MakeAndModel>
<pwg:SerialNumber>0</pwg:SerialNumber>
<scan:UUID>%[2]s</scan:UUID>
<scan:Platen><scan:PlatenInputCaps>
<scan:MinWidth>30</scan:MinWidth><scan:MinHeight>30</scan:MinHeight>
<scan:MaxWidth>%[3]d</scan:MaxWidth><scan:MaxHeight>%[4]d</scan:MaxHeight>
<scan:MaxPhysicalWidth>%[3]d</scan:MaxPhysicalWidth><scan:MaxPhysicalHeight>%[4]d</scan:MaxPhysicalHeight>
<scan:MaxOpticalXResolution>%[6]d</scan:MaxOpticalXResolution><scan:MaxOpticalYResolution>%[6]d</scan:MaxOpticalYResolution>
<scan:MaxScanRegions>1</scan:MaxScanRegions>
<scan:SettingProfiles><scan:SettingProfile name="0">
<scan:ColorModes><scan:ColorMode>BlackAndWhite1</scan:ColorMode><scan:ColorMode>Grayscale8</scan:ColorMode><scan:ColorMode>RGB24</scan:ColorMode></scan:ColorModes>
<scan:ColorSpaces><scan:ColorSpace>RGB</scan:ColorSpace></scan:ColorSpaces>
<scan:SupportedResolutions><scan:DiscreteResolutions>%[5]s</scan:DiscreteResolutions></scan:SupportedResolutions>
<scan:DocumentFormats><pwg:DocumentFormat>application/pdf</pwg:DocumentFormat><pwg:DocumentFormat>image/jpeg</pwg:DocumentFormat><pwg:DocumentFormat>image/png</pwg:DocumentFormat></scan:DocumentFormats>
</scan:SettingProfile></scan:SettingProfiles>
<scan:SupportedIntents><scan:Intent>Preview</scan:Intent><scan:Intent>TextAndGraphic</scan:Intent><scan:Intent>Photo</scan:Intent></scan:SupportedIntents>
</scan:PlatenInputCaps></scan:Platen>
</scan:ScannerCapabilities>`, ns, s.UUID, i.MaxW/4, i.MaxH/4, res.String(), top)
}

// OwnMachine lets through only requests that come from this computer to one of
// its own addresses, even when the listener is open to the network: Windows
// reaches an announced scanner through the network address.
func OwnMachine(names []string, h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// a computer that talks to itself uses the same address on both ends
		var here net.IP
		if a, ok := r.Context().Value(http.LocalAddrContextKey).(*net.TCPAddr); ok {
			here = a.IP
		}
		own := func(ip net.IP) bool { return ip != nil && (ip.IsLoopback() || ip.Equal(here)) }
		from, _, _ := net.SplitHostPort(r.RemoteAddr)
		host := r.Host
		if n, _, err := net.SplitHostPort(host); err == nil {
			host = n
		}
		known := own(net.ParseIP(strings.Trim(host, "[]")))
		for _, n := range names {
			known = known || strings.EqualFold(strings.TrimSuffix(strings.TrimSuffix(host, "."), ".local"), n)
		}
		if !own(net.ParseIP(from)) || !known || r.Header.Get("Origin") != "" {
			http.Error(w, "this computer only", http.StatusForbidden)
			return
		}
		h.ServeHTTP(w, r)
	})
}
