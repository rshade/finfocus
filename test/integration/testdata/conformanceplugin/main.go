// Command conformanceplugin serves the SDK mock and identifies the actual transport in Name.
// A binary whose name contains "allocator" advertises allocation without serving it.
// One whose name contains "hang" never answers GetPluginInfo, and one whose name
// contains "refuse" fails it.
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
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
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

type hangingPlugin struct {
	*plugintesting.MockPlugin
}

func (hangingPlugin) GetPluginInfo(
	ctx context.Context,
	_ *pbc.GetPluginInfoRequest,
) (*pbc.GetPluginInfoResponse, error) {
	<-ctx.Done()
	return nil, ctx.Err()
}

type refusingPlugin struct {
	*plugintesting.MockPlugin
}

func (refusingPlugin) GetPluginInfo(
	context.Context,
	*pbc.GetPluginInfoRequest,
) (*pbc.GetPluginInfoResponse, error) {
	return nil, status.Error(codes.Unavailable, "discovery refused")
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
	switch name := filepath.Base(os.Args[0]); {
	case strings.Contains(name, "allocator"):
		plugin = brokenAllocator{mock}
	case strings.Contains(name, "hang"):
		plugin = hangingPlugin{mock}
	case strings.Contains(name, "refuse"):
		plugin = refusingPlugin{mock}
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
