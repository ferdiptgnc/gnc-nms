// Command fakerouteros serves the demo router of routerostest over TLS, for
// the dev stack only. Its certificate is kept on disk, so the pin GNC NMS
// stored survives restarts.
package main

import (
	"context"
	"flag"
	"log"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"

	"gncnms/internal/routeros/routerostest"
)

func main() {
	listen := flag.String("listen", "127.0.0.12:8729", "address to listen on")
	certFile := flag.String("cert", "", "certificate file, created when missing")
	keyFile := flag.String("key", "", "key file, created when missing")
	user := flag.String("user", "gnc-nms", "accepted user name")
	password := flag.String("password", "gnc-demo-api", "accepted password")
	flag.Parse()

	for _, f := range []string{*certFile, *keyFile} {
		if f == "" {
			continue
		}
		if err := os.MkdirAll(filepath.Dir(f), 0o755); err != nil {
			log.Fatal(err)
		}
	}
	leases, pools, used, neighbors := routerostest.Demo()
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	srv, err := routerostest.Start(routerostest.Options{
		Listen: *listen, User: *user, Password: *password,
		Leases: leases, Pools: pools, Used: used, Neighbors: neighbors,
		CertFile: *certFile, KeyFile: *keyFile,
	})
	if err != nil {
		log.Fatal(err)
	}
	log.Printf("fake RouterOS API on %s, certificate %s", srv.Addr(), srv.Fingerprint())
	<-ctx.Done()
	if err := srv.Close(); err != nil {
		log.Print(err)
	}
}
