package main

import (
	"fmt"
	"log"
	"net/http"
	"time"

	"github.com/tmaxmax/go-sse"
)



func main() {
	server := &sse.Server{}
	

	go publisMsg(server)
	
	if err := http.ListenAndServe(":8080", server); err != nil {
		log.Fatal(err)
	}

}



func publisMsg(server *sse.Server) {
	msg := &sse.Message{}

	msg.AppendData("halloWorld")
	
	ticker := time.NewTicker(time.Second)
	
	defer ticker.Stop()

	for range ticker.C {
		// _ = server.Publish(msg)
		if err := server.Publish(msg); err != nil {
			fmt.Println("publish error:", err)
		}	
	}
}

