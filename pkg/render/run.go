package render

import (
	"context"
	"errors"
	"fmt"
)

// Run renders req with r through h and commits the output if the renderer
// succeeds. A renderer that fails or panics leaves no output (INV-7, FR-23);
// a request with no document or a context that is done is refused before the
// renderer starts.
func Run(ctx context.Context, r Renderer, req Request, h *DirHost) (err error) {
	defer func() {
		if p := recover(); p != nil {
			h.Abort()
			name := "renderer"
			if info, e := r.Info(context.Background()); e == nil && info.Name != "" {
				name = info.Name
			}
			err = fmt.Errorf("render: %s panicked: %v", name, p)
		}
	}()
	if req.Document == nil {
		return errors.New("render: the request has no document")
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := r.Render(ctx, req, h); err != nil {
		h.Abort()
		return err
	}
	if err := ctx.Err(); err != nil {
		h.Abort()
		return err
	}
	return h.Commit()
}
