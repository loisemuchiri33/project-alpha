package main

import (
	"fmt"
	"os"

	"github.com/zeni-lending/backend/internal/auth"
)

func main() {
	h, err := auth.HashPassword("zenivision2030!")
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	fmt.Print(h)
}
