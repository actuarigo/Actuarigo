package runner

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"encoding/csv"
	"encoding/gob"
	"fmt"
	"io"
	"strconv"
	"strings"

	"github.com/actuarigo/actuarigo/internal/buildstamp"
	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/actuarigo/actuarigo/projection"
)

// lcfFormat starts an encoded line result's header. A change to what the
// encoding holds raises the version (5: decoded size, 6: treaty aggregate
// PVs, 7: paid-up addition reserves and dividend deposit treatment, 8: the
// in-force file's absent columns, 9: the positive market value adjustments
// on surrender).
const lcfFormat = "actuarigo-lcf 9"

// lcfHeader is the build's part of the header an encoded line result
// starts with, one text line before the gzip stream: the format, the
// engine version and the Go build's VCS revision (with "+modified" for a
// build with local changes), from the running binary
// (runtime/debug.ReadBuildInfo); the line ends with the result's decoded
// size, " bytes=<n>" (lcfSizeField). A result encoded by another binary is
// not read back (decodeLineResult).
//
// A binary whose build records no VCS revision (go run, a test binary, a
// build outside a checkout) writes "engine=(devel) revision=", and that
// header matches any other such build's at the same format version.
// The disk store is disabled for these builds (reproducible).
func lcfHeader() string {
	version, revision := buildIdentity()
	return fmt.Sprintf("%s engine=%s revision=%s", lcfFormat, version, revision)
}

// lcfSizeField ends the header line: the gob stream's size, decoded.
const lcfSizeField = " bytes="

// splitHeader is a header line's build part (lcfHeader) and its decoded
// size; ok is false for a line without a size.
func splitHeader(line string) (build string, size int64, ok bool) {
	line, ok = strings.CutSuffix(line, "\n")
	if !ok {
		return "", 0, false
	}
	i := strings.LastIndex(line, lcfSizeField)
	if i < 0 {
		return "", 0, false
	}
	n, err := strconv.ParseInt(line[i+len(lcfSizeField):], 10, 64)
	if err != nil || n < 0 {
		return "", 0, false
	}
	return line[:i], n, true
}

// sizeDigits is the size field's width: the header is written before the
// body with the field zero, then the field is filled in place
// (encodeLineResult), so the result is encoded once.
const sizeDigits = 20

// countWriter passes writes to w and counts their bytes.
type countWriter struct {
	w io.Writer
	n int64
}

func (c *countWriter) Write(p []byte) (int, error) {
	n, err := c.w.Write(p)
	c.n += int64(n)
	return n, err
}

// buildIdentity is the running binary's module version and VCS revision
// ("+modified" appended for a build with local changes); "" for what the
// build does not record. An empty revision says nothing about the code:
// two builds without one look the same here (see lcfHeader).
func buildIdentity() (version, revision string) {
	in := buildstamp.Read()
	revision = in.Revision
	if in.Modified {
		revision += "+modified"
	}
	return in.Module, revision
}

// maxLCFHeader bounds the header line read back.
const maxLCFHeader = 1 << 10

// lineResultWire is a line result as encoded: its fields exported for gob,
// and the load report as the rows load_report.csv holds. The nil-or-empty
// distinctions the runner reads (anchoring factors given or not, streamed
// files kept or not) are carried as flags: gob sends neither a nil nor an
// empty map or slice.
type lineResultWire struct {
	Result        projection.RunResult
	Anchored      bool
	Factors       map[string]float64
	HasFactors    bool
	Unanchored    map[string]float64
	HasUnanchored bool
	Rejected      int
	// RejectedReasons is the rejected rows by reason (lineInfo's
	// rejectedReasons, VB01_1f); nil when no row was rejected.
	RejectedReasons    map[string]int
	HasRejectedReasons bool
	Face               map[string]float64
	HasFace            bool
	// LoadReport is load_report.csv's bytes, as written from the result;
	// HasLoadReport is false for a result without a load report.
	// GroupsAt is the byte of LoadReport where the groups warning's row
	// goes, when the writing run gives one (groupsWarning).
	LoadReport    []byte
	GroupsAt      int
	HasLoadReport bool
	// NotAppliedAt is the byte of LoadReport where a sensitivity's
	// not-applied rows go (notAppliedRows, the writing run's).
	NotAppliedAt int
	Streamed     []streamedFile
	KeptStreamed bool
	InforceSHA   string
	// ReadWarnings, MidTermWarning and FaceChangeNote are the run log's
	// warnings and note on the records as read (lineResult.readWarnings).
	ReadWarnings   []string
	MidTermWarning string
	FaceChangeNote string
	// Absent are the in-force file's absent columns (lineResult.absent).
	Absent []projection.AbsentColumn
}

// encodeLineResult appends lr to b: the header (lcfHeader and the decoded
// size), then the result in gob inside gzip, encoded once: the size is
// counted on the way into gzip and written into the header's fixed-width
// field after. float64s are written bit for bit.
func encodeLineResult(b *bytes.Buffer, lr *lineResult) error {
	wire := lineResultWire{Result: lr.res, Streamed: lr.streamed, KeptStreamed: lr.streamed != nil, InforceSHA: lr.inforceSHA,
		ReadWarnings: lr.readWarnings, MidTermWarning: lr.midTermWarning, FaceChangeNote: lr.faceChangeNote, Absent: lr.absent}
	if info := lr.info; info != nil {
		wire.Anchored, wire.Rejected = info.anchored, info.rejected
		wire.Factors, wire.HasFactors = info.factors, info.factors != nil
		wire.Unanchored, wire.HasUnanchored = info.unanchored, info.unanchored != nil
		wire.Face, wire.HasFace = info.face, info.face != nil
		wire.RejectedReasons, wire.HasRejectedReasons = info.rejectedReasons, info.rejectedReasons != nil
	}
	if lr.report != nil || lr.loadReportCSV != nil {
		b, at, naAt, err := lr.loadReportBytes()
		if err != nil {
			return err
		}
		wire.LoadReport, wire.GroupsAt, wire.NotAppliedAt, wire.HasLoadReport = b, at, naAt, true
	}
	b.WriteString(lcfHeader() + lcfSizeField)
	at := b.Len()
	b.WriteString(strings.Repeat("0", sizeDigits) + "\n")
	zw := gzip.NewWriter(b)
	size := &countWriter{w: zw}
	if err := gob.NewEncoder(size).Encode(&wire); err != nil {
		zw.Close()
		return err
	}
	if err := zw.Close(); err != nil {
		return err
	}
	digits := fmt.Sprintf("%0*d", sizeDigits, size.n)
	if len(digits) != sizeDigits {
		return fmt.Errorf("line result: size %d does not fit the header", size.n)
	}
	copy(b.Bytes()[at:], digits)
	return nil
}

// decodeLineResult reads a line result encodeLineResult wrote. A header
// other than the running binary's (another format, engine version or
// revision) is a miss, not an error: it returns nil and no error, and the
// line is projected. A decoded size over yamlx.MaxLCFBytes or the in-flight
// limit, as the header records it, is an error before anything is decoded,
// which the store logs as a miss; so is a stream longer or shorter than its
// header says. The result has no ledger in its report: the line it is
// written with gives it (preparedLine.adopt).
func decodeLineResult(r io.Reader) (*lineResult, error) {
	br := bufio.NewReader(io.LimitReader(r, maxLCFHeader))
	line, err := br.ReadString('\n')
	if err != nil {
		return nil, nil // a miss: not a line result
	}
	build, size, ok := splitHeader(line)
	if !ok || build != lcfHeader() {
		return nil, nil // a miss: not this binary's, or not a line result
	}
	if size > yamlx.MaxLCFBytes {
		return nil, fmt.Errorf("line result: %w", yamlx.OverLimit("the stored result's decoded size", size, yamlx.MaxLCFBytes, "MaxLCFBytes, the largest stored result read back; it is projected again"))
	}
	// The decompressed result is held in flight (projection.InFlightLimit).
	if limit := projection.InFlightLimit(); size > limit {
		return nil, fmt.Errorf("line result: %w", yamlx.OverLimit("the stored result's decoded size held in flight", size, limit, "the in-flight memory limit; it is projected again"))
	}
	// What the header line read ahead of the gzip stream, then the rest.
	rest := io.MultiReader(bytes.NewReader(peekBuffered(br)), r)
	zr, err := gzip.NewReader(rest)
	if err != nil {
		return nil, fmt.Errorf("line result: %w", err)
	}
	defer zr.Close()
	// At most the header's size is read: a stream longer than it says is
	// an error, never more memory than was checked.
	lim := &io.LimitedReader{R: zr, N: size + 1}
	wrongSize := func() error {
		return fmt.Errorf("line result: the stream is not the %d bytes its header says", size)
	}
	var wire lineResultWire
	if err := gob.NewDecoder(lim).Decode(&wire); err != nil {
		if lim.N <= 0 {
			return nil, wrongSize()
		}
		return nil, fmt.Errorf("line result: %w", err)
	}
	// To the gzip stream's end, where its checksum is checked: a byte
	// changed on disk is an error, never a result read back wrong.
	if _, err := io.Copy(io.Discard, lim); err != nil {
		return nil, fmt.Errorf("line result: %w", err)
	}
	if lim.N != 1 {
		return nil, wrongSize()
	}
	lr := &lineResult{res: wire.Result, inforceSHA: wire.InforceSHA, replay: true,
		readWarnings: wire.ReadWarnings, midTermWarning: wire.MidTermWarning, faceChangeNote: wire.FaceChangeNote, absent: wire.Absent}
	if lr.res.Groups == nil {
		lr.res.Groups = map[string]*projection.Aggregate{}
	}
	info := &lineInfo{anchored: wire.Anchored, rejected: wire.Rejected,
		factors: orEmpty(wire.Factors, wire.HasFactors), unanchored: orEmpty(wire.Unanchored, wire.HasUnanchored), face: orEmpty(wire.Face, wire.HasFace)}
	if wire.HasRejectedReasons {
		info.rejectedReasons = wire.RejectedReasons
		if info.rejectedReasons == nil {
			info.rejectedReasons = map[string]int{}
		}
	}
	lr.info = info
	if wire.HasLoadReport {
		lr.loadReportCSV, lr.groupsAt, lr.notAppliedAt = wire.LoadReport, wire.GroupsAt, wire.NotAppliedAt
		if lr.loadReportCSV == nil {
			lr.loadReportCSV = []byte{}
		}
	}
	if wire.KeptStreamed {
		lr.streamed = wire.Streamed
		if lr.streamed == nil {
			lr.streamed = []streamedFile{}
		}
	}
	return lr, nil
}

// peekBuffered is what br has read ahead and not yet given out.
func peekBuffered(br *bufio.Reader) []byte {
	b, _ := br.Peek(br.Buffered())
	return b
}

// orEmpty is m, or an empty map for one that was set (has) but came back
// nil (gob sends no empty map).
func orEmpty(m map[string]float64, has bool) map[string]float64 {
	if has && m == nil {
		return map[string]float64{}
	}
	if !has {
		return nil
	}
	return m
}

// loadReportBytes is load_report.csv's bytes as writeLoadReport writes
// them with no groups warning and no not-applied rows, the byte where that
// warning's row goes and the byte where those rows go.
func (lr *lineResult) loadReportBytes() ([]byte, int, int, error) {
	if lr.report == nil {
		return lr.loadReportCSV, lr.groupsAt, lr.notAppliedAt, nil
	}
	var b bytes.Buffer
	w := csv.NewWriter(&b)
	w.Write(loadReportHeader)
	marks := [2]int{-1, -1}
	mark := func(i int) { w.Flush(); marks[i] = b.Len() }
	if err := lr.report.rows(w, lr.grouped, "", nil, mark); err != nil {
		return nil, 0, 0, err
	}
	w.Flush()
	for i := range marks {
		if marks[i] < 0 {
			marks[i] = b.Len()
		}
	}
	return b.Bytes(), marks[0], marks[1], w.Error()
}
