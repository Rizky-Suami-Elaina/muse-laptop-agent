//go:build !windows

package main

import "fmt"

func initPlatform() {}

func isElevated() bool {
	return false
}

func screenSize() (int, int) {
	return 0, 0
}

func captureJPEG(quality, maxWidth int) ([]byte, error) {
	return nil, fmt.Errorf("capture hanya tersedia di Windows")
}

func doMouseMove(x, y int) error {
	return fmt.Errorf("input hanya tersedia di Windows")
}

func doMouseClick(x, y int, button string) error {
	return fmt.Errorf("input hanya tersedia di Windows")
}

func doMouseScroll(dx, dy int) error {
	return fmt.Errorf("input hanya tersedia di Windows")
}

func doKeyType(text string) error {
	return fmt.Errorf("input hanya tersedia di Windows")
}

func doKeyPress(key string) error {
	return fmt.Errorf("input hanya tersedia di Windows")
}
