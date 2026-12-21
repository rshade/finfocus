// Command conformanceplugin serves the SDK mock and identifies the actual transport in Name.
// A binary whose name contains "allocator" advertises allocation without serving it.
package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"log"
	"net"
	"os"
	"path/filepath"
	"strings"

	"google.golang.org/grpc"
	"google.golang.org/grpc/test/bufconn"

	pbc "github.com/rshade/finfocus-spec/sdk/go/proto/finfocus/v1"
	plugintesting "github.com/rshade/finfocus-spec/sdk/go/testing"
)

type brokenAllocator struct {
	*plugintesting.MockPlugin
}

func (p brokenAllocator) GetPluginInfo(
	ctx context.Context,
	req *pbc.GetPluginInfoRequest,
) (*pbc.GetPluginInfoResponse, error) {
	info, err := p.MockPlugin.GetPluginInfo(ctx, req)
	if err == nil {
		info.Capabilities = append(info.Capabilities, pbc.PluginCapability_PLUGIN_CAPABILITY_ALLOCATION)
	}
	return info, err
}

func main() {
	port := flag.Int("port", 0, "TCP port")
	stdio := flag.Bool("stdio", false, "serve gRPC over standard streams")
	flag.Parse()

	srv := grpc.NewServer()
	mock := plugintesting.NewMockPlugin()
	mock.PluginName = "tcp"
	if *stdio {
		mock.PluginName = "stdio"
	}
	var plugin pbc.CostSourceServiceServer = mock
	if strings.Contains(filepath.Base(os.Args[0]), "allocator") {
		plugin = brokenAllocator{mock}
	}
	pbc.RegisterCostSourceServiceServer(srv, plugin)
	if *stdio {
		listener := bufconn.Listen(1024 * 1024)
		go func() { _ = srv.Serve(listener) }()
		conn, err := listener.Dial()
		if err != nil {
			log.Fatal(err)
		}
		go func() { _, _ = io.Copy(conn, os.Stdin) }()
		_, _ = io.Copy(os.Stdout, conn)
		return
	}
	listener, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", *port))
	if err != nil {
		log.Fatal(err)
	}
	fmt.Printf("PORT=%d\n", *port)
	log.Fatal(srv.Serve(listener))
}
