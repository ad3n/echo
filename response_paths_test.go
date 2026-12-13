package echo

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

type (
	streamReaderOnly struct{ io.Reader }

	streamPanicReader struct{}
)

func (streamPanicReader) Read([]byte) (int, error) {
	panic("read failed")
}

func TestStreamCleanupAndReuse(t *testing.T) {
	rec := httptest.NewRecorder()
	c := New().NewContext(nil, rec)
	require.PanicsWithValue(t, "read failed", func() {
		_ = c.Stream(http.StatusCreated, MIMEOctetStream, streamPanicReader{})
	})
	require.False(t, c.dswInUse)
	require.Zero(t, c.dsw)
	require.Empty(t, rec.Header().Get(HeaderContentType))
	require.False(t, c.orgResponse.Committed)

	payload := strings.Repeat("abc", 25000)
	require.NoError(t, c.Stream(http.StatusAccepted, MIMETextPlainCharsetUTF8, streamReaderOnly{strings.NewReader(payload)}))
	require.Equal(t, http.StatusAccepted, rec.Code)
	require.Equal(t, payload, rec.Body.String())
	require.False(t, c.dswInUse)
	require.Zero(t, c.dsw)

	rec = httptest.NewRecorder()
	c.Reset(nil, rec)
	require.NoError(t, c.Stream(http.StatusCreated, MIMEOctetStream, io.LimitReader(strings.NewReader("abcdef"), 3)))
	require.Equal(t, "abc", rec.Body.String())
	require.Equal(t, http.StatusCreated, rec.Code)
}

func TestStreamInsideJSON(t *testing.T) {
	e := New()
	e.JSONSerializer = jsonpTestSerializer{serialize: func(c *Context) error {
		outer := c.Response()
		err := c.Stream(http.StatusCreated, MIMEApplicationJSON, strings.NewReader("true"))
		require.Same(t, outer, c.Response())
		require.True(t, c.dswInUse)
		return err
	}}
	rec := httptest.NewRecorder()
	c := e.NewContext(nil, rec)
	require.NoError(t, c.JSON(http.StatusOK, nil))
	require.Equal(t, http.StatusCreated, rec.Code)
	require.Equal(t, "true", rec.Body.String())
	require.False(t, c.dswInUse)
}

func TestJSONPRestoresModifiedContentType(t *testing.T) {
	e := New()
	e.JSONSerializer = jsonpTestSerializer{serialize: func(c *Context) error {
		c.Response().Header().Add(HeaderContentType, MIMEApplicationJSON)
		_, err := io.WriteString(c.Response(), "true")
		return err
	}}
	rec := httptest.NewRecorder()
	c := e.NewContext(nil, rec)
	require.NoError(t, c.JSONP(http.StatusOK, "cb", true))
	require.Equal(t, []string{MIMEApplicationJavaScriptCharsetUTF8}, rec.Result().Header.Values(HeaderContentType))
	require.Equal(t, "cb(true);", rec.Body.String())
}

func BenchmarkResponsePaths(b *testing.B) {
	for _, name := range []string{"WriterTo", "Reader", "ReaderFreshHeader", "JSONP"} {
		b.Run(name, func(b *testing.B) {
			w := &nopResponseWriter{}
			w.Header().Set(HeaderContentType, MIMEOctetStream)
			c := New().NewContext(nil, w)
			r := new(strings.Reader)
			var src io.Reader = r
			if name != "WriterTo" {
				src = &streamReaderOnly{r}
			}

			b.ReportAllocs()
			for b.Loop() {
				c.Reset(nil, w)
				if name == "ReaderFreshHeader" || name == "JSONP" {
					clear(w.h)
				}

				if name == "JSONP" {
					if err := c.JSONP(http.StatusOK, "cb", true); err != nil {
						b.Fatal(err)
					}

					continue
				}

				r.Reset("response body")
				if err := c.Stream(http.StatusCreated, MIMEOctetStream, src); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}
