package main

/*
#include <stdlib.h>
*/
import "C"
import "playlet/service"

//export PlayletRequest
func PlayletRequest(input *C.char) *C.char {
	return C.CString(service.Request(C.GoString(input)))
}

func main() {}
