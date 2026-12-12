//go:build !windows

package main

import "fmt"

func main() { fmt.Println("The spawn detector runs on Windows only.") }
