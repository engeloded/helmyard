package main

import "runtime"

// hostOS is the system the program runs on, and goos the one it acts for: a test can change it.
const hostOS = runtime.GOOS

var goos = hostOS
