package parquetcache

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/actuarigo/actuarigo/internal/layout"
	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/parquet-go/parquet-go"
	"github.com/parquet-go/parquet-go/compress/snappy"
)

// Result names a complete artifact for precisely one source snapshot and recipe.
// Cached is true if an existing artifact's footer and schema were verified.
type Result struct {
	Path         string
	Key          string
	SourceSHA256 string
	Rows         int64
	Cached       bool
}

type contextReader struct {
	ctx context.Context
	r   io.Reader
}

func (r contextReader) Read(p []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	return r.r.Read(p)
}

// Build hashes the source in place, checks the cache, then streams a second
// pass into Parquet on a miss. Both passes must hash identically before output
// or a deterministic failure is published. Use Service.Schedule on load paths.
// root is caller-owned disposable storage.
func Build(ctx context.Context, root string, req Request) (Result, error) {
	if req.layout == nil || root == "" {
		return Result{}, errors.New("parquetcache: cache root and valid request are required")
	}
	if err := ctx.Err(); err != nil {
		return Result{}, err
	}
	// Delete sharing on Windows lets an editor save over the input while
	// this background worker is still reading its existing file handle.
	source, err := yamlx.OpenShared(req.source)
	if err != nil {
		return Result{}, err
	}
	defer source.Close()
	st, err := source.Stat()
	if err != nil {
		return Result{}, err
	}
	if !st.Mode().IsRegular() {
		return Result{}, errors.New("parquetcache: source must be a regular file")
	}
	return buildFrom(ctx, root, req, source)
}

func buildFrom(ctx context.Context, root string, req Request, source io.ReadSeeker) (Result, error) {
	h := sha256.New()
	if _, err := io.Copy(h, contextReader{ctx, source}); err != nil {
		return Result{}, err
	}
	sourceHash := hex.EncodeToString(h.Sum(nil))
	h.Reset()
	h.Write([]byte(sourceHash))
	h.Write(req.recipe)
	key := hex.EncodeToString(h.Sum(nil))
	path := filepath.Join(root, key[:2], key+".parquet")
	result := Result{Path: path, Key: key, SourceSHA256: sourceHash}
	schema := schemaFor(req.columns)
	if n, ok := cached(path, key, schema); ok {
		if err := ctx.Err(); err != nil {
			return Result{}, err
		}
		result.Rows, result.Cached = n, true
		return result, nil
	}
	if failure := rememberedFailure(path, key); failure != nil {
		if err := ctx.Err(); err != nil {
			return Result{}, err
		}
		return Result{}, failure
	}
	if _, err := source.Seek(0, io.SeekStart); err != nil {
		return Result{}, err
	}
	w, commit, abort, err := yamlx.CreateAtomic(filepath.Join(root, "tmp"))
	if err != nil {
		return Result{}, err
	}
	defer abort()
	h.Reset()
	secondPass := io.TeeReader(contextReader{ctx, source}, h)
	result.Rows, err = convert(ctx, w, secondPass, req, key, sourceHash, schema)
	if ctx.Err() != nil {
		return Result{}, ctx.Err()
	}
	var inputErr *inputError
	if err != nil && !errors.As(err, &inputErr) {
		return Result{}, err
	}
	// A fail-fast parse may leave unread bytes. Hash them without parsing so a
	// failure is remembered only for a fully verified, unchanged source.
	if _, readErr := io.Copy(io.Discard, secondPass); readErr != nil {
		return Result{}, readErr
	}
	if hex.EncodeToString(h.Sum(nil)) != sourceHash {
		return Result{}, errors.New("parquetcache: source changed during conversion; reschedule it")
	}
	if err != nil {
		var pathErr *os.PathError
		if errors.As(err, &pathErr) {
			return Result{}, err
		}
		if err := ctx.Err(); err != nil {
			return Result{}, err
		}
		return Result{}, rememberFailure(root, path, key, inputErr.error)
	}
	if err := ctx.Err(); err != nil {
		return Result{}, err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return Result{}, err
	}
	if err := commit(path); err != nil {
		if _, ok := cached(path, key, schema); !ok {
			return Result{}, err
		}
	}
	return result, nil
}

// inputError identifies a parse/mapping error, as distinct from a failed write.
// Cancellation and source I/O failures are never remembered.
type inputError struct{ error }

func (e *inputError) Unwrap() error { return e.error }

func convert(ctx context.Context, w io.Writer, source io.Reader, req Request, key, sourceHash string, schema *parquet.Schema) (int64, error) {
	pw := parquet.NewWriter(w, schema, parquet.Compression(&snappy.Codec{}),
		parquet.MaxRowsPerRowGroup(8192), parquet.PageBufferSize(16*1024),
		parquet.KeyValueMetadata("actuarigo.cache.key", key),
		parquet.KeyValueMetadata("actuarigo.source.sha256", sourceHash),
		parquet.KeyValueMetadata("actuarigo.recipe", string(req.recipe)))
	reader, err := layout.NewReaderWithOptions(source, req.layout, req.readerOptions)
	if err != nil {
		return 0, &inputError{err}
	}
	row := make(parquet.Row, 0, len(req.columns))
	var writeErr error
	reader.Accept = func(r *layout.Row) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		row = row[:0]
		for i, c := range req.columns {
			var text string
			if c.Attribute {
				text, _ = r.Attribute(c.Name)
			} else {
				text = r.Fields[c.Index]
			}
			var err error
			row, err = appendValue(row, c, text, i)
			if err != nil {
				return fmt.Errorf("field %s: %w", c.Name, err)
			}
		}
		_, writeErr = pw.WriteRows([]parquet.Row{row})
		return writeErr
	}
	var rows int64
	for {
		if err := ctx.Err(); err != nil {
			return 0, err
		}
		err := reader.Next()
		if err == io.EOF {
			break
		}
		if writeErr != nil {
			return 0, writeErr
		}
		if err != nil {
			return 0, &inputError{err}
		}
		rows++
	}
	// Close exactly once, on success. Error paths discard the atomic temp file
	// without writing a footer for an artifact that will never be published.
	if err := pw.Close(); err != nil {
		return 0, err
	}
	return rows, nil
}

func schemaFor(columns []column) *parquet.Schema {
	group := parquet.Group{}
	for _, c := range columns {
		var node parquet.Node
		switch c.Kind {
		case layout.Integer:
			node = parquet.Leaf(parquet.Int64Type)
		case layout.Number:
			node = parquet.Leaf(parquet.DoubleType)
		case layout.Date:
			node = parquet.Date()
		case layout.Switch:
			node = parquet.Leaf(parquet.BooleanType)
		case layout.List:
			node = parquet.List(parquet.String())
		default:
			node = parquet.String()
		}
		group[c.Name] = parquet.Optional(node)
	}
	return parquet.NewSchema("actuarigo_input", group)
}

func appendValue(row parquet.Row, c column, text string, index int) (parquet.Row, error) {
	if text == "" {
		return append(row, parquet.NullValue().Level(0, 0, index)), nil
	}
	var v parquet.Value
	switch c.Kind {
	case layout.Integer:
		x, err := strconv.ParseInt(text, 10, 64)
		if err != nil {
			return row, err
		}
		v = parquet.Int64Value(x)
	case layout.Number:
		x, err := yamlx.ParseFinite(text)
		if err != nil {
			return row, err
		}
		v = parquet.DoubleValue(x)
	case layout.Date:
		x, err := time.Parse(yamlx.DateLayout, text)
		if err != nil {
			return row, err
		}
		v = parquet.Int32Value(int32(x.Unix() / 86400))
	case layout.Switch:
		x, err := yamlx.ParseYesNo(text)
		if err != nil {
			return row, err
		}
		v = parquet.BooleanValue(x)
	case layout.List:
		for i, entry := range strings.Split(text, "|") {
			rep := 0
			if i > 0 {
				rep = 1
			}
			row = append(row, parquet.ByteArrayValue([]byte(entry)).Level(rep, 2, index))
		}
		return row, nil
	default:
		v = parquet.ByteArrayValue([]byte(text))
	}
	return append(row, v.Level(0, 1, index)), nil
}

func cached(path, key string, schema *parquet.Schema) (int64, bool) {
	f, err := os.Open(path)
	if err != nil {
		return 0, false
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return 0, false
	}
	p, err := parquet.OpenFile(f, st.Size())
	if err != nil {
		return 0, false
	}
	got, ok := p.Lookup("actuarigo.cache.key")
	return p.NumRows(), ok && got == key && parquet.EqualNodes(p.Schema(), schema)
}
