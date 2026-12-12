package platform

import "github.com/gofiber/fiber/v2"

// Router registers routes on a Fiber router and puts fixed middleware (for example
// authentication) in front of every handler. Unlike fiber.Router.Group with a handler,
// it does not affect other routes that share the prefix.
type Router struct {
	r  fiber.Router
	mw []fiber.Handler
}

// NewRouter wraps r; mw runs before every handler registered through it.
func NewRouter(r fiber.Router, mw ...fiber.Handler) *Router {
	return &Router{r: r, mw: mw}
}

func (r *Router) chain(h []fiber.Handler) []fiber.Handler {
	out := make([]fiber.Handler, 0, len(r.mw)+len(h))
	out = append(out, r.mw...)
	return append(out, h...)
}

func (r *Router) Get(path string, h ...fiber.Handler)    { r.r.Get(path, r.chain(h)...) }
func (r *Router) Post(path string, h ...fiber.Handler)   { r.r.Post(path, r.chain(h)...) }
func (r *Router) Put(path string, h ...fiber.Handler)    { r.r.Put(path, r.chain(h)...) }
func (r *Router) Patch(path string, h ...fiber.Handler)  { r.r.Patch(path, r.chain(h)...) }
func (r *Router) Delete(path string, h ...fiber.Handler) { r.r.Delete(path, r.chain(h)...) }
