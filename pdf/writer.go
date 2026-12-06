package pdf

import (
	"bytes"
	"compress/zlib"
	"crypto/md5"
	"fmt"
	"io"
	"log/slog"
	"maps"
	"math"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync/atomic"
	"time"
)

var (
	// Logger is initialized to write to io.Discard and the default log level is
	// math.MaxInt, so it should never write anything.
	Logger          *slog.Logger
	pdfNameReplacer = strings.NewReplacer(" ", "#20", "/", "#2f", "#", "#23", "(", "#28", ")", "#29")
)

func init() {
	Logger = slog.New(slog.NewTextHandler(io.Discard, &slog.HandlerOptions{Level: slog.Level(math.MaxInt)}))
}

// Objectnumber represents a PDF object number
type Objectnumber int

// Ref returns a reference to the object number
func (o Objectnumber) Ref() string {
	return strconv.Itoa(int(o)) + " 0 R"
}

// String returns a reference to the object number
func (o Objectnumber) String() string {
	return strconv.Itoa(int(o))
}

// Dict is a dictionary where each key begins with a slash (/). Each value can
// be a string, an array or another dictionary.
type Dict map[Name]any

// Get the PDF representation of a dictionary
func serializeDict(d Dict) string {
	return hashToString(d, 0)
}

// Array is a list of anything
type Array []any

// Name represents a PDF name such as Adobe Green. The String() method prepends
// a / (slash) to the name if not present.
type Name string

func (n Name) String() string {
	r, _ := strings.CutPrefix(string(n), "/")
	return "/" + pdfNameReplacer.Replace(r)
}

// Pages is the parent page structure
type Pages struct {
	Pages  []*Page
	objnum Objectnumber
}

// An Annotation is a PDF element that is additional to the text, such as a
// hyperlink or a note.
type Annotation struct {
	Dictionary   Dict
	Subtype      Name
	Action       string
	Rect         [4]float64   // x1, y1, x2, y2
	Objectnumber Objectnumber // pre-reserved object number (0 = auto-assign)
}

// Separation represents a spot color
type Separation struct {
	ID         string
	Name       string
	Obj        Objectnumber
	ICCProfile Objectnumber
	C          float64
	M          float64
	Y          float64
	K          float64
}

// Page contains information about a single page.
type Page struct {
	Resources
	Dict          Dict // Additional dictionary entries such as "/Trimbox"
	contentStream *Object
	Annotations   []Annotation
	Group         *TransparencyGroup // nil for a page without a page group
	Objnum        Objectnumber       // The "/Page" object
	Width         float64
	Height        float64
	OffsetX       float64
	OffsetY       float64
}

// Outline represents PDF bookmarks. To create outlines, you need to assign
// previously created Dest items to the outline. When Open is true, the PDF
// viewer shows the child outlines.
type Outline struct {
	Title        string
	Dest         string
	Children     []*Outline
	objectNumber Objectnumber
	Open         bool
}

// PDF is the central point of writing a PDF file.
type PDF struct {
	outfile          io.Writer
	sticky           *stickyWriter // outfile; remembers the first write error
	Catalog          Dict
	InfoDict         Dict
	NameDestinations map[String]*NameDest
	names            Dict
	objectlocations  map[Objectnumber]int64
	pages            *Pages

	// having a zlib writer here and using reset removes lots
	// of allocations that would happen with
	// a new zlib writer for each stream
	zlibWriter        *zlib.Writer
	Colorspaces       []*Separation
	DefaultRGB        Objectnumber // color space object for DeviceRGB on every page and in shadings, 0 for none
	Outlines          []*Outline
	DefaultOffsetX    float64
	DefaultOffsetY    float64
	DefaultPageWidth  float64
	DefaultPageHeight float64
	version           Version
	NoPages           int // set when PDF is finished
	lastEOL           int64
	nextobject        Objectnumber
	pos               int64
	// idCounter backs nextID(); it is per-PDF so that nested PDF writers
	// (e.g. an in-memory placeholder image built while the main document is
	// being assembled) never disturb the host document's /F… and /ImgBag…
	// numbering. Each PDF therefore deterministically numbers from 1.
	idCounter int64
	// extGStates caches the indirect objects written by WriteExtGState,
	// keyed by their content-derived ResourceName, so equal parameter sets
	// are written only once per document. Lazily allocated.
	extGStates map[Name]*Object
	// forms holds the Form XObjects of the document in the order of AddForm.
	forms []*Form
}

// nextID returns a fresh per-PDF sequence number used for the internal
// resource names of fonts (/F1, /F2 …) and images (/ImgBag1, …). Keeping it
// on the PDF (rather than a package global) guarantees uniqueness within a
// single document and isolation between documents built in the same process.
func (pw *PDF) nextID() int {
	return int(atomic.AddInt64(&pw.idCounter, 1))
}

// NewPDFWriter initializes and returns a PDF writer targeting file. It sets PDF
// version 1.7, prepares internal maps, a reusable zlib writer, and starts
// object numbering at 1 (object 0 is the free head entry).
func NewPDFWriter(file io.Writer) *PDF {
	// The per-PDF idCounter (zero value) makes a fresh PDF always start at
	// /F1, /F2, … regardless of any prior or nested PDF rendered in the same
	// process (e.g. glu's multi-pass aux-convergence loop, or an in-memory
	// placeholder image generated while the main document is assembled).
	pw := PDF{
		version:          Version17,
		NameDestinations: make(map[String]*NameDest),
		objectlocations:  make(map[Objectnumber]int64),
		zlibWriter:       zlib.NewWriter(io.Discard),
		names:            make(Dict),
		InfoDict:         make(Dict),
	}
	pw.sticky = &stickyWriter{w: file}
	pw.outfile = pw.sticky
	pw.nextobject = 1
	pw.objectlocations[0] = 0
	pw.pages = &Pages{}
	return &pw
}

// SetVersion overrides the default PDF version. Intended for callers that
// express version intent via a higher-level concept (e.g. Format in
// boxesandglue). Must be called before the first byte is written.
func (pw *PDF) SetVersion(v Version) {
	pw.version = v
}

// GetCatalogNameTreeDict returns the Dict for the specified name. If it does
// not exist, it is created.
func (pw *PDF) GetCatalogNameTreeDict(dict Name) Dict {
	if pw.names[dict] == nil {
		pw.names[dict] = make(Dict)
	}
	return pw.names[dict].(Dict)
}

func (pw *PDF) writePDFHead() error {
	s := fmt.Sprintf("%%PDF-%s\n%%\x80\x80\x80\x80", pw.version)
	n, err := fmt.Fprint(pw.outfile, s)
	pw.pos += int64(n)
	return err
}

func (pw *PDF) ensureHeader() error {
	if pw.pos == 0 {
		return pw.writePDFHead()
	}
	return nil
}

// Print writes the string to the PDF file
func (pw *PDF) Print(s string) error {
	if err := pw.ensureHeader(); err != nil {
		return err
	}
	n, err := fmt.Fprint(pw.outfile, s)
	pw.pos += int64(n)
	return err
}

// Println writes the string to the PDF file and adds a newline.
func (pw *PDF) Println(s string) error {
	if err := pw.ensureHeader(); err != nil {
		return err
	}
	n, err := fmt.Fprintln(pw.outfile, s)
	pw.pos += int64(n)
	return err
}

// Printf writes the formatted string to the PDF file.
func (pw *PDF) Printf(format string, a ...any) error {
	if err := pw.ensureHeader(); err != nil {
		return err
	}
	n, err := fmt.Fprintf(pw.outfile, format, a...)
	pw.pos += int64(n)
	return err
}

// AddPage adds a page to the PDF file. The content stream must a stream object
// (i.e. an object with data). Pass 0 for the page object number if you don't
// pre-allocate an object number for the page.
func (pw *PDF) AddPage(content *Object, page Objectnumber) *Page {
	pg := &Page{
		Width:   pw.DefaultPageWidth,
		Height:  pw.DefaultPageHeight,
		OffsetX: pw.DefaultOffsetX,
		OffsetY: pw.DefaultOffsetY,
	}
	if page == 0 {
		page = pw.NextObject()
	}
	pg.contentStream = content
	content.ForceStream = true
	pg.Objnum = page
	pw.pages.Pages = append(pw.pages.Pages, pg)
	return pg
}

// NextObject returns the next free object number
func (pw *PDF) NextObject() Objectnumber {
	pw.nextobject++
	return pw.nextobject - 1
}

// pdfDate returns a PDF-compliant CreationDate string.
// If t is the zero value, the current local time (time.Now()) is used.
//
// PDF format: D:YYYYMMDDHHmmSSOHH'mm'
// Example:    D:20251114123045+01'00'
func pdfDate(t time.Time) string {
	if t.IsZero() {
		t = time.Now()
	}

	// Go layout "20060102150405-0700" -> YYYYMMDDHHmmSS±HHMM
	s := t.Format("20060102150405-0700")

	// Split into date/time and offset parts
	dateTime := s[:14] // YYYYMMDDHHmmSS
	sign := s[14:15]   // + or -
	hour := s[15:17]   // offset hour
	min := s[17:19]    // offset minute

	// Build PDF date string
	return fmt.Sprintf("(D:%s%s%s'%s')", dateTime, sign, hour, min)
}

func (pw *PDF) writeInfoDict() (*Object, error) {
	if pw.version.hasInfoDict() {
		info := pw.NewObject()
		info.Dictionary = pw.InfoDict
		if info.Dictionary == nil {
			info.Dictionary = make(Dict)
		}
		if info.Dictionary["Producer"] == nil {
			info.Dictionary["Producer"] = stringToPDF("baseline-pdf/boxes and glue")
		}
		if info.Dictionary["Creator"] == nil {
			info.Dictionary["Creator"] = stringToPDF("baseline-pdf")
		}
		if info.Dictionary["CreationDate"] == nil {
			info.Dictionary["CreationDate"] = pdfDate(time.Now())
		}
		info.Save()
		return info, nil
	}
	return nil, nil
}

func (pw *PDF) writeDocumentCatalogAndPages() (Objectnumber, error) {
	var err error
	usedFaces := make(map[*Face]bool)
	usedImages := make(map[*Imagefile]bool)
	markUsed := func(r *Resources) {
		for _, img := range r.Images {
			usedImages[img] = true
		}
		for _, face := range r.Faces {
			usedFaces[face] = true
		}
	}
	// Write all page streams:
	for _, page := range pw.pages.Pages {
		markUsed(&page.Resources)
		if err = page.contentStream.Save(); err != nil {
			return 0, err
		}
	}
	for _, form := range pw.forms {
		markUsed(&form.Resources)
	}

	// Page streams are finished. Now the /Page dictionaries with
	// references to the streams and the parent
	// Pages objects have to be placed in the file

	//  We need to know in advance where the parent object is written (/Pages)
	pagesObj := pw.NewObject()

	// write out all images to the PDF
	// In order to create reproducible PDFs, let's write the image in a certain order.
	sortedImages := make([]*Imagefile, 0, len(usedImages))
	for k := range usedImages {
		sortedImages = append(sortedImages, k)
	}
	sort.Slice(sortedImages, func(i, j int) bool {
		return sortedImages[i].id < sortedImages[j].id
	})

	for _, img := range sortedImages {
		if err := img.finish(); err != nil {
			return 0, err
		}
	}

	if len(pw.pages.Pages) == 0 {
		return 0, fmt.Errorf("no pages in document")
	}

	// The references to images exist only now.
	for _, form := range pw.forms {
		if err = form.save(); err != nil {
			return 0, err
		}
	}

	for _, page := range pw.pages.Pages {
		obj := pw.NewObjectWithNumber(page.Objnum)
		resHash := pw.resourceDict(&page.Resources)
		pageHash := Dict{
			"Type":     "/Page",
			"Contents": page.contentStream.ObjectNumber.Ref(),
			"Parent":   pagesObj.ObjectNumber.Ref(),
		}
		// MediaBox must be [llx lly urx ury] = [OffsetX OffsetY OffsetX+Width OffsetY+Height]
		if page.OffsetX != pw.DefaultOffsetX || page.OffsetY != pw.DefaultOffsetY ||
			page.Width != pw.DefaultPageWidth || page.Height != pw.DefaultPageHeight {

			urx := page.OffsetX + page.Width
			ury := page.OffsetY + page.Height
			pageHash["MediaBox"] = fmt.Sprintf("[%s %s %s %s]",
				FloatToPoint(page.OffsetX),
				FloatToPoint(page.OffsetY),
				FloatToPoint(urx),
				FloatToPoint(ury),
			)
		}
		if len(resHash) > 0 {
			pageHash["Resources"] = resHash
		}
		if page.Group != nil {
			pageHash["Group"] = page.Group.dict()
		}

		annotationObjectNumbers := make([]string, len(page.Annotations))
		for i, annot := range page.Annotations {
			var annotObj *Object
			if annot.Objectnumber != 0 {
				annotObj = pw.NewObjectWithNumber(annot.Objectnumber)
			} else {
				annotObj = pw.NewObject()
			}
			annotDict := Dict{
				"Type":    "/Annot",
				"Subtype": annot.Subtype.String(),
				"A":       annot.Action,
				"Rect":    fmt.Sprintf("[%s %s %s %s]", FloatToPoint(annot.Rect[0]), FloatToPoint(annot.Rect[1]), FloatToPoint(annot.Rect[2]), FloatToPoint(annot.Rect[3])),
			}
			maps.Copy(annotDict, annot.Dictionary)

			annotObj.Dict(annotDict)
			if err := annotObj.Save(); err != nil {
				return 0, err
			}
			annotationObjectNumbers[i] = annotObj.ObjectNumber.Ref()
		}
		if len(annotationObjectNumbers) > 0 {
			pageHash["Annots"] = "[" + strings.Join(annotationObjectNumbers, " ") + "]"
		}
		maps.Copy(pageHash, page.Dict)
		obj.Dict(pageHash)
		obj.Save()
	}

	// The pages object
	kids := make([]string, len(pw.pages.Pages))
	for i, v := range pw.pages.Pages {
		kids[i] = v.Objnum.Ref()
	}

	pw.pages.objnum = pagesObj.ObjectNumber
	urx := pw.DefaultOffsetX + pw.DefaultPageWidth
	ury := pw.DefaultOffsetY + pw.DefaultPageHeight
	pagesObj.Dict(Dict{
		"Type":  "/Pages",
		"Kids":  "[ " + strings.Join(kids, " ") + " ]",
		"Count": fmt.Sprint(len(pw.pages.Pages)),
		"MediaBox": fmt.Sprintf("[%s %s %s %s]",
			FloatToPoint(pw.DefaultOffsetX), FloatToPoint(pw.DefaultOffsetY),
			FloatToPoint(urx), FloatToPoint(ury),
		),
	})
	if err = pagesObj.Save(); err != nil {
		return 0, err
	}

	// outlines
	var outlinesOjbNum Objectnumber

	if pw.Outlines != nil {
		outlinesOjb := pw.NewObject()
		first, last, count, err := pw.writeOutline(outlinesOjb, pw.Outlines)
		if err != nil {
			return 0, err
		}

		outlinesOjb.Dictionary = Dict{
			"Type":  "/Outlines",
			"First": first.Ref(),
			"Last":  last.Ref(),
			"Count": fmt.Sprintf("%d", count),
		}
		outlinesOjbNum = outlinesOjb.ObjectNumber

		if err = outlinesOjb.Save(); err != nil {
			return 0, err
		}
	}

	catalog := pw.NewObject()
	dictCatalog := Dict{
		"Type":  "/Catalog",
		"Pages": pw.pages.objnum.Ref(),
	}
	if pw.Outlines != nil {
		dictCatalog["/Outlines"] = outlinesOjbNum.Ref()
	}

	if len(pw.NameDestinations) != 0 {
		type name struct {
			name String
			onum Objectnumber
		}
		destnames := make([]name, 0, len(pw.NameDestinations))

		sortedNames := make([]String, 0, len(pw.NameDestinations))
		for destname := range pw.NameDestinations {
			sortedNames = append(sortedNames, destname)
		}
		slices.Sort(sortedNames)
		for _, n := range sortedNames {
			nd := pw.NameDestinations[n]
			nd.objectnumber, err = pw.writeDestObj(nd.PageObjectnumber, nd.X, nd.Y)
			if err != nil {
				return 0, err
			}
			destnames = append(destnames, name{name: nd.Name, onum: nd.objectnumber})
		}

		var limitsAry, namesAry Array
		limitsAry = append(limitsAry, destnames[0].name)
		limitsAry = append(limitsAry, destnames[len(destnames)-1].name)
		for _, n := range destnames {
			namesAry = append(namesAry, String(n.name))
			namesAry = append(namesAry, n.onum.Ref())
		}

		destNameTree := Dict{
			"Limits": Serialize(limitsAry),
			"Names":  Serialize(namesAry),
		}

		pw.names["Dests"] = destNameTree
	}

	if len(pw.names) > 0 {
		dictCatalog["Names"] = pw.names
	}
	maps.Copy(dictCatalog, pw.Catalog)
	catalog.Dict(dictCatalog)
	if err = catalog.Save(); err != nil {
		return 0, err
	}

	// write out all font descriptors and files into the PDF
	sortedFaces := make([]*Face, 0, len(usedFaces))
	for k := range usedFaces {
		sortedFaces = append(sortedFaces, k)
	}
	sort.Slice(sortedFaces, func(i, j int) bool {
		return sortedFaces[i].FaceID < sortedFaces[j].FaceID
	})

	for _, f := range sortedFaces {
		if err = f.finish(); err != nil {
			return 0, err
		}
	}

	return catalog.ObjectNumber, nil
}

func (pw *PDF) writeDestObj(page Objectnumber, x, y float64) (Objectnumber, error) {
	obj := pw.NewObject()
	dest := fmt.Sprintf("[%s /XYZ %0.5g %0.5g null]", page.Ref(), x, y)
	obj.Dict(Dict{
		"D": dest,
	})

	if err := obj.Save(); err != nil {
		return 0, err
	}
	return obj.ObjectNumber, nil
}

func (pw *PDF) writeOutline(parentObj *Object, outlines []*Outline) (first Objectnumber, last Objectnumber, c int, err error) {
	for _, outline := range outlines {
		outline.objectNumber = pw.NextObject()
	}

	c = 0
	for i, outline := range outlines {
		c++
		outlineObj := pw.NewObjectWithNumber(outline.objectNumber)
		outlineDict := Dict{}
		outlineDict["Parent"] = parentObj.ObjectNumber.Ref()
		outlineDict["Title"] = stringToPDF(outline.Title)
		outlineDict["Dest"] = Serialize(outline.Dest)

		if i < len(outlines)-1 {
			outlineDict["Next"] = outlines[i+1].objectNumber.Ref()
		} else {
			last = outline.objectNumber
		}
		if i > 0 {
			outlineDict["Prev"] = outlines[i-1].objectNumber.Ref()
		} else {
			first = outline.objectNumber
		}

		if len(outline.Children) > 0 {
			var cldFirst, cldLast Objectnumber
			var count int
			cldFirst, cldLast, count, err = pw.writeOutline(outlineObj, outline.Children)
			if err != nil {
				return
			}
			outlineDict["First"] = cldFirst.Ref()
			outlineDict["Last"] = cldLast.Ref()
			if outline.Open {
				outlineDict["Count"] = fmt.Sprintf("%d", count)
			} else {
				outlineDict["Count"] = "-1"
			}
			c += count
		}
		outlineObj.Dictionary = outlineDict
		outlineObj.Save()
	}
	return
}

// Finish writes the trailer and xref section but does not close the file.
func (pw *PDF) Finish() error {
	err := pw.finish()
	// a failed write is the cause of whatever came after it
	if pw.sticky.err != nil {
		return pw.sticky.err
	}
	return err
}

// stickyWriter passes writes on until one fails, then fails every write with
// that error, so that a failure in the middle of the file is not lost when
// the later writes of the xref table and trailer seem to work.
type stickyWriter struct {
	w   io.Writer
	err error
}

func (s *stickyWriter) Write(p []byte) (int, error) {
	if s.err != nil {
		return 0, s.err
	}
	n, err := s.w.Write(p)
	s.err = err
	return n, err
}

func (pw *PDF) finish() error {
	dc, err := pw.writeDocumentCatalogAndPages()
	if err != nil {
		return err
	}

	infodict, err := pw.writeInfoDict()
	if err != nil {
		return err
	}

	// XRef section
	type chunk struct {
		positions []int64
		startOnum Objectnumber
	}
	objectChunks := []chunk{}
	var curchunk *chunk
	for i := Objectnumber(0); i <= pw.nextobject; i++ {
		if loc, ok := pw.objectlocations[i]; ok {
			if curchunk == nil {
				curchunk = &chunk{
					startOnum: i,
				}
			}
			curchunk.positions = append(curchunk.positions, loc)
		} else {
			if curchunk == nil {
				// the PDF might be corrupt
			} else {
				objectChunks = append(objectChunks, *curchunk)
				curchunk = nil
			}
		}
	}

	var str strings.Builder

	for _, chunk := range objectChunks {
		startOnum := chunk.startOnum
		str.WriteString(strconv.Itoa(int(chunk.startOnum)))
		str.WriteByte(' ')
		str.WriteString(strconv.Itoa(len(chunk.positions)))
		str.WriteByte('\n')
		for i, pos := range chunk.positions {
			writeZeroPadded10(&str, int(pos))
			if int(startOnum)+i == 0 {
				str.WriteString(" 65535 f \n")
			} else {
				str.WriteString(" 00000 n \n")
			}
		}
	}

	xrefpos := pw.pos
	pw.Println("xref")
	pw.Print(str.String())
	sum := fmt.Sprintf("%X", md5.Sum([]byte(str.String())))

	trailer := Dict{
		"Size": strconv.Itoa(int(pw.nextobject)),
		"Root": dc.Ref(),
		"ID":   "[<" + sum + "> <" + sum + ">]",
	}
	if infodict != nil {
		trailer["Info"] = infodict.ObjectNumber.Ref()
	}

	if err = pw.Println("trailer"); err != nil {
		return err
	}

	pw.outHash(trailer)

	if err = pw.Printf("\nstartxref\n%d\n%%%%EOF\n", xrefpos); err != nil {
		return err
	}
	pw.NoPages = len(pw.pages.Pages)
	return nil
}

// FinishAndClose writes the trailer and xref section and closes the file if it
// implements io.Closer.
func (pw *PDF) FinishAndClose() error {
	if err := pw.Finish(); err != nil {
		return err
	}
	if closer, ok := pw.sticky.w.(io.Closer); ok {
		return closer.Close()
	}
	return nil
}

// Size returns the current size of the PDF file (number of bytes).
func (pw *PDF) Size() int64 {
	return pw.pos
}

// hashToString converts a PDF dictionary to a string including the paired angle
// brackets (<< ... >>).
func hashToString(h Dict, level int) string {
	var b bytes.Buffer
	b.WriteString("<<\n")
	keys := make([]Name, 0, len(h))
	for v := range h {
		keys = append(keys, v)
	}
	sort.Slice(keys, func(i, j int) bool {
		if keys[i] == "Type" {
			return true
		}
		if keys[j] == "Type" {
			return false
		}
		return keys[i] < keys[j]
	})

	for _, key := range keys {
		writeSpaces(&b, level+1)
		b.WriteString(key.String())
		b.WriteByte(' ')
		b.WriteString(serializeLevel(h[key], level+1))
		b.WriteByte('\n')
	}
	writeSpaces(&b, level)
	b.WriteString(">>")
	return b.String()
}

func (pw *PDF) outHash(h Dict) {
	pw.Print(hashToString(h, 0))
}

// Write an end of line (EOL) marker to the file if it is not on a EOL already.
func (pw *PDF) eol() {
	if pw.pos == 0 {
		_ = pw.writePDFHead() // a write error is kept by the sticky writer and returned by Finish
	}
	if pw.pos != pw.lastEOL {
		pw.Println("")
		pw.lastEOL = pw.pos
	}
}

// Write a start object marker with the next free object. We prepend a newline
// before the "N 0 obj" line. The object's byte offset (used by xref) must point
// to the 'N' of that line; hence pos+1.
func (pw *PDF) startObject(onum Objectnumber) error {
	var position int64
	if pw.pos == 0 {
		var err error
		if err = pw.writePDFHead(); err != nil {
			return err
		}
	}
	position = pw.pos + 1
	pw.objectlocations[onum] = position
	pw.Printf("\n%d 0 obj\n", onum)
	return nil
}

// Write a simple "endobj" to the PDF file.
func (pw *PDF) endObject() {
	pw.eol()
	pw.Println("endobj")
}
