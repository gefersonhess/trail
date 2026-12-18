package server

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	_ "image/gif"  // registers GIF for image.DecodeConfig
	_ "image/jpeg" // registers JPEG for image.DecodeConfig
	_ "image/png"  // registers PNG for image.DecodeConfig

	"github.com/gefersonhess/trail/internal/git"
	"github.com/gefersonhess/trail/internal/protocol"
)

const (
	// maxImageBytes bounds an image review/image sends: a picture in a
	// README is far smaller, and the whole of it travels in one message.
	maxImageBytes = 8 << 20
	// maxImagePixels bounds what a client decodes, so a small file can't
	// unpack into gigabytes.
	maxImagePixels = 4096 * 4096
)

func (s *session) image(ctx context.Context, raw json.RawMessage) (any, error) {
	params, err := protocol.ParseImageParams(raw)
	if err != nil {
		return nil, protocol.NewError(protocol.InvalidParams, err.Error())
	}
	rv, ok := s.reviews.get(params.Review)
	if !ok {
		return nil, protocol.NewError(protocol.ReviewNotFound, "no open review "+string(params.Review))
	}
	at := rv.head
	if params.Side == protocol.SideBase {
		at = rv.mergeBase
	}
	size, err := rv.repo.Stat(ctx, at, params.Path)
	if errors.Is(err, git.ErrFileNotFound) {
		return nil, protocol.NewError(protocol.FileNotFound,
			fmt.Sprintf("no file %s at the review's %s", params.Path, params.Side))
	}
	if err != nil {
		return nil, fmt.Errorf("checking the image: %w", err)
	}
	if size > maxImageBytes {
		return nil, protocol.NewError(protocol.FileTooLarge,
			fmt.Sprintf("%s is %d bytes, over the %d an image may have", params.Path, size, maxImageBytes))
	}
	content, err := rv.repo.ReadFile(ctx, at, params.Path)
	if err != nil {
		return nil, fmt.Errorf("reading the image: %w", err)
	}
	cfg, format, err := image.DecodeConfig(bytes.NewReader(content))
	if err != nil {
		return nil, protocol.NewError(protocol.NotAnImage, params.Path+" is not a PNG, JPEG or GIF image")
	}
	if cfg.Width <= 0 || cfg.Height <= 0 || cfg.Width > maxImagePixels || cfg.Height > maxImagePixels || cfg.Width*cfg.Height > maxImagePixels {
		return nil, protocol.NewError(protocol.NotAnImage,
			fmt.Sprintf("%s is %dx%d pixels, over the %d an image may have", params.Path, cfg.Width, cfg.Height, maxImagePixels))
	}
	return protocol.ImageResult{Format: format, Data: content, Width: cfg.Width, Height: cfg.Height}, nil
}
