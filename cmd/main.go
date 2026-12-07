package main

import (
	"log"
	"net/http"
	"stream-fast/service"

	"github.com/tmaxmax/go-sse"
)



func main() {
	server := &sse.Server{}


	// daftarkan controller disini
	
	go service.PublisMsg(server)
	
	if err := http.ListenAndServe(":8080", server); err != nil {
		log.Fatal(err)
	}

}
