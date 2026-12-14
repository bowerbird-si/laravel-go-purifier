package purifier_test

import (
	"fmt"

	"github.com/bowerbird-si/laravel-go-purifier"
)

func Example() {
	p, err := purifier.New(purifier.DefaultConfig())
	if err != nil {
		panic(err)
	}
	out, err := p.Clean("<strong>Field notes</strong>", nil)
	if err != nil {
		panic(err)
	}
	fmt.Println(out)
	// Output: <p><strong>Field notes</strong></p>
}
