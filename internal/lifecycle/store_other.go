//go:build !linux

package lifecycle

import "fmt"

func (s Store) Read() (Inventory, error) {
	return Inventory{}, fmt.Errorf("local module inventory is supported on Linux")
}
