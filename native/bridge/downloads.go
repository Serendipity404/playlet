package main

// #cgo android CFLAGS: -DPLAYLET_JNI
import "C"
import "playlet/service"

//export PlayletDownloadsBusy
func PlayletDownloadsBusy() C.int {
	if service.DownloadsBusy() {
		return 1
	}
	return 0
}
