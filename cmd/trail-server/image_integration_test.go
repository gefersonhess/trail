//go:build integration

package main_test

import (
	"bytes"
	be "encoding/binary"
	"encoding/json"
	"hash/crc32"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func imageRequest(id int, params map[string]any) string {
	raw, err := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": id, "method": "review/image", "params": params})
	if err != nil {
		panic(err)
	}
	return string(raw)
}

func pngOf(t *testing.T, w, h int) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	img.Set(0, 0, color.RGBA{R: 255, A: 255})
	var buf bytes.Buffer
	require.NoError(t, png.Encode(&buf, img))
	return buf.Bytes()
}

// imageRepo is fileRepo with a picture, and a PNG header claiming more
// pixels than a client may decode, on the feature branch.
func imageRepo(t *testing.T) (*repo, []byte) {
	t.Helper()
	r := fileRepo(t)
	pic := pngOf(t, 3, 2)
	require.NoError(t, os.MkdirAll(filepath.Join(r.dir, "docs"), 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(r.dir, "docs", "shot.png"), pic, 0o644))
	huge := pngOf(t, 1, 1)
	be.BigEndian.PutUint32(huge[16:20], 5000)
	be.BigEndian.PutUint32(huge[20:24], 5000)
	be.BigEndian.PutUint32(huge[29:33], crc32.ChecksumIEEE(huge[12:29]))
	require.NoError(t, os.WriteFile(filepath.Join(r.dir, "huge.png"), huge, 0o644))
	r.commit("pictures")
	return r, pic
}

func TestReviewImage(t *testing.T) {
	t.Parallel()
	r, pic := imageRepo(t)
	c := startClient(t)
	opened := c.call(open(1, map[string]any{"repo": map[string]string{"path": r.dir}, "base": "main", "head": "feature"}))
	require.Nil(t, opened.Error, "%+v", opened.Error)

	got := c.call(imageRequest(2, map[string]any{"review": "r1", "side": "head", "path": "docs/shot.png"}))
	require.Nil(t, got.Error, "%+v", got.Error)
	var result struct {
		Format string `json:"format"`
		Data   []byte `json:"data"`
		Width  int    `json:"width"`
		Height int    `json:"height"`
	}
	require.NoError(t, json.Unmarshal(got.Result, &result))
	assert.Equal(t, "png", result.Format)
	assert.Equal(t, pic, result.Data)
	assert.Equal(t, [2]int{3, 2}, [2]int{result.Width, result.Height})
}

func TestReviewImage_Errors(t *testing.T) {
	t.Parallel()
	r, _ := imageRepo(t)
	c := startClient(t)
	opened := c.call(open(1, map[string]any{"repo": map[string]string{"path": r.dir}, "base": "main", "head": "feature"}))
	require.Nil(t, opened.Error, "%+v", opened.Error)

	tests := []struct {
		name     string
		params   map[string]any
		wantCode int
	}{
		{name: "unknown review", params: map[string]any{"review": "r9", "side": "head", "path": "docs/shot.png"}, wantCode: 1004},
		{name: "an image only the head has, at the base", params: map[string]any{"review": "r1", "side": "base", "path": "docs/shot.png"}, wantCode: 1009},
		{name: "a path out of the repository", params: map[string]any{"review": "r1", "side": "head", "path": "../shot.png"}, wantCode: 1009},
		{name: "a file that isn't an image", params: map[string]any{"review": "r1", "side": "head", "path": "api/users.go"}, wantCode: 1013},
		{name: "a header claiming too many pixels", params: map[string]any{"review": "r1", "side": "head", "path": "huge.png"}, wantCode: 1013},
		{name: "a file over the size limit", params: map[string]any{"review": "r1", "side": "head", "path": "big.txt"}, wantCode: 1010},
		{name: "an unknown side", params: map[string]any{"review": "r1", "side": "main", "path": "docs/shot.png"}, wantCode: -32602},
	}
	for i, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := c.call(imageRequest(i+2, tt.params))

			require.NotNil(t, got.Error)
			assert.Equal(t, tt.wantCode, got.Error.Code, got.Error.Message)
		})
	}
}
