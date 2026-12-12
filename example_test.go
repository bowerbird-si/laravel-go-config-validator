package configvalidator_test

import (
	"fmt"

	"github.com/bowerbird-si/laravel-go-config-validator"
)

// The quick start: the README shows this example, and CI runs it.
func Example() {
	fmt.Println(configvalidator.Version != "")
	// Output: true
}
