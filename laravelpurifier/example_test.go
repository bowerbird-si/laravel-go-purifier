package laravelpurifier_test

import (
	laravel "go.laravel.com"
	"go.laravel.com/config"
	"go.laravel.com/routing"
	"go.laravel.com/web"

	"github.com/bowerbird-si/laravel-go-purifier/laravelpurifier"
)

func Example() {
	opts := laravel.Options{
		Packages: []laravel.Package{laravelpurifier.New()},
		Routes: laravel.Routes{
			API: func(route *routing.Router, _ *config.Config) {
				route.Post("/clean", func(r *web.Request) *web.Response {
					var body struct {
						HTML string `json:"html"`
					}
					if err := r.JSONInto(&body); err != nil {
						return web.Fail(err)
					}
					html, err := laravelpurifier.Clean(r.Context(), body.HTML, nil)
					if err != nil {
						return web.Fail(err)
					}
					return web.Text(html)
				})
			},
		},
	}
	app, err := laravel.New(opts)
	if err != nil {
		panic(err)
	}
	defer app.Close()
}
