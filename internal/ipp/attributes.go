package ipp

import (
	"time"

	"scx3200/internal/qpdl"
)

// Unprintable margins in hundredths of a millimetre.
const (
	marginX = 380
	marginY = 530
)

// MakeModel is the name Windows shows.
const MakeModel = "Samsung SCX-3200 Series"

func mediaSize(m qpdl.Media) Attr {
	return collection("media-size", []Attr{integer("x-dimension", m.W), integer("y-dimension", m.H)})
}

func mediaCol(m qpdl.Media, source string) []Attr {
	return []Attr{
		mediaSize(m),
		integer("media-top-margin", marginY), integer("media-bottom-margin", marginY),
		integer("media-left-margin", marginX), integer("media-right-margin", marginX),
		keyword("media-source", source), keyword("media-type", "stationery"),
		keyword("media-size-name", m.PWG),
	}
}

func (p *Printer) attributes(host string) []Attr {
	var names []string
	var sizes, database [][]Attr
	for _, m := range qpdl.Medias {
		names = append(names, m.PWG)
		sizes = append(sizes, mediaSize(m).Values[0].Col)
		database = append(database, mediaCol(m, "main"), mediaCol(m, "manual"))
	}
	def := qpdl.Medias[0]

	p.mu.Lock()
	state, queued := 3, 0
	changed := p.boot
	for _, j := range p.jobs {
		if !j.over() {
			queued++
		}
		if j.state == jobProcessing || j.state == jobStopped {
			state = 4
		}
		for _, t := range []time.Time{j.started, j.finished} {
			if t.After(changed) {
				changed = t
			}
		}
	}
	p.mu.Unlock()
	reasons := p.port.Reasons()
	if len(reasons) == 0 {
		reasons = []string{"none"}
	}
	http := "http://" + host
	now := time.Now()

	return []Attr{
		{"charset-configured", str(tagCharset, "utf-8")},
		{"charset-supported", str(tagCharset, "us-ascii", "utf-8")},
		boolean("color-supported", false),
		keyword("compression-supported", "none", "gzip", "deflate"),
		integer("copies-default", 1),
		intRange("copies-supported", 1, 999),
		mime("document-format-default", "image/pwg-raster"),
		mime("document-format-supported", "image/pwg-raster", "image/jpeg", "image/png", "application/octet-stream"),
		enum("finishings-default", 3),
		enum("finishings-supported", 3),
		{"generated-natural-language-supported", str(tagLanguage, "en")},
		keyword("identify-actions-default", "display"),
		keyword("identify-actions-supported", "display"),
		keyword("ipp-features-supported", "ipp-everywhere"),
		keyword("ipp-versions-supported", "1.1", "2.0"),
		keyword("job-creation-attributes-supported", "copies", "media", "media-col", "sides", "print-color-mode",
			"print-quality", "printer-resolution", "orientation-requested", "output-bin", "finishings"),
		boolean("job-ids-supported", true),
		keyword("media-default", def.PWG),
		keyword("media-ready", def.PWG),
		keyword("media-supported", names...),
		integer("media-top-margin-supported", marginY),
		integer("media-bottom-margin-supported", marginY),
		integer("media-left-margin-supported", marginX),
		integer("media-right-margin-supported", marginX),
		collection("media-col-default", mediaCol(def, "main")),
		collection("media-col-ready", mediaCol(def, "main")),
		collection("media-col-database", database...),
		keyword("media-col-supported", "media-size", "media-top-margin", "media-bottom-margin", "media-left-margin",
			"media-right-margin", "media-source", "media-type", "media-size-name"),
		collection("media-size-supported", sizes...),
		keyword("media-source-supported", "main", "manual"),
		keyword("media-type-supported", "stationery"),
		keyword("multiple-document-handling-supported", "separate-documents-uncollated-copies"),
		boolean("multiple-document-jobs-supported", false),
		integer("multiple-operation-time-out", 300),
		keyword("multiple-operation-time-out-action", "abort-job"),
		{"natural-language-configured", str(tagLanguage, "en")},
		enum("operations-supported", opPrintJob, opValidateJob, opCreateJob, opSendDocument, opCancelJob,
			opGetJobAttrs, opGetJobs, opGetPrinter, opCancelMyJobs, opCloseJob, opIdentify),
		enum("orientation-requested-default", 3),
		enum("orientation-requested-supported", 3, 4, 5, 6),
		keyword("output-bin-default", "face-down"),
		keyword("output-bin-supported", "face-down"),
		boolean("page-ranges-supported", false),
		integer("pages-per-minute", 16),
		keyword("pdl-override-supported", "attempted"),
		boolean("preferred-attributes-supported", false),
		keyword("print-color-mode-default", "monochrome"),
		keyword("print-color-mode-supported", "monochrome", "auto"),
		keyword("print-content-optimize-default", "auto"),
		keyword("print-content-optimize-supported", "auto"),
		enum("print-quality-default", 4),
		enum("print-quality-supported", 4),
		keyword("print-rendering-intent-default", "auto"),
		keyword("print-rendering-intent-supported", "auto"),
		text("printer-device-id", "MFG:Samsung;MDL:SCX-3200 Series;CMD:PWGRaster,JPEG,PNG;CLS:PRINTER;DES:"+MakeModel+";"),
		outOfBand("printer-geo-location", tagUnknown),
		keyword("printer-get-attributes-supported", "document-format"),
		uri("printer-icons", http+"/icon.png"),
		text("printer-info", MakeModel+" (USB)"),
		boolean("printer-is-accepting-jobs", true),
		text("printer-location", ""),
		text("printer-make-and-model", MakeModel),
		uri("printer-more-info", http+"/"),
		name("printer-name", "SCX-3200"),
		text("printer-organization", ""),
		text("printer-organizational-unit", ""),
		resolution("printer-resolution-default", qpdl.DPI),
		resolution("printer-resolution-supported", qpdl.DPI),
		enum("printer-state", state),
		keyword("printer-state-reasons", reasons...),
		text("printer-state-message", ""),
		integer("printer-state-change-time", p.uptime(changed)),
		dateTime("printer-state-change-date-time", changed),
		integer("printer-config-change-time", 1),
		dateTime("printer-config-change-date-time", p.boot),
		dateTime("printer-current-time", now),
		{"printer-supply", []Value{{Tag: tagOctets, Data: []byte(
			"index=1;class=supplyThatIsConsumed;type=toner;unit=percent;maxcapacity=100;level=-2;colorantname=black;")}}},
		text("printer-supply-description", "Black toner (level not reported)"),
		uri("printer-supply-info-uri", http+"/"),
		integer("printer-up-time", p.uptime(now)),
		uri("printer-uri-supported", "ipp://"+host+"/ipp/print"),
		uri("printer-uuid", "urn:uuid:"+p.uuid[len(p.uuid)-36:]),
		resolution("pwg-raster-document-resolution-supported", qpdl.DPI),
		keyword("pwg-raster-document-sheet-back", "normal"),
		keyword("pwg-raster-document-type-supported", "sgray_8", "srgb_8", "black_1"),
		integer("queued-job-count", queued),
		keyword("sides-default", "one-sided"),
		keyword("sides-supported", "one-sided"),
		keyword("uri-authentication-supported", "none"),
		keyword("uri-security-supported", "none"),
		keyword("which-jobs-supported", "completed", "not-completed"),
	}
}
