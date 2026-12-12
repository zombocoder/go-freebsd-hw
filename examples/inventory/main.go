// Command inventory prints the machine's hardware inventory as JSON, the
// way an installer would collect it before planning.
package main

import (
	"context"
	"encoding/json"
	"log"
	"os"

	"github.com/zombocoder/go-freebsd-hw"
)

func main() {
	c, err := hw.New()
	if err != nil {
		log.Fatal(err)
	}
	defer c.Close()
	inv, err := c.Discover(context.Background(), hw.DiscoverOptions{})
	if err != nil {
		log.Fatal(err)
	}
	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	if err := enc.Encode(inv); err != nil {
		log.Fatal(err)
	}
}
