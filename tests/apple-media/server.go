// Start the release's HTTP media handler with a synthetic folder on this runner only.
package main

import (
    "log"
    "net/http"
    "net/netip"
    "os"
    "time"

    "chazeum.local/nas/vpn/library"
)

func main() {
    const address = "127.0.0.1:17610"
    media, err := library.NewMedia(os.Args[1], "http://"+address, netip.MustParsePrefix("127.0.0.0/8"))
    if err != nil { log.Fatal(err) }
    defer media.Root.Close()
    server := http.Server{Addr: address, Handler: media, ReadHeaderTimeout: 5*time.Second}
    log.Fatal(server.ListenAndServe())
}
