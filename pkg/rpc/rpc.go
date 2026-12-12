// Package rpc — gRPC между сервисами (этап 8.5). Контракт описан в proto/catalog.proto;
// сервис зарегистрирован вручную с JSON-кодеком, чтобы сборка не требовала protoc.
package rpc

import (
	"context"
	"encoding/json"

	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/encoding"
)

type jsonCodec struct{}

func (jsonCodec) Marshal(v any) ([]byte, error)      { return json.Marshal(v) }
func (jsonCodec) Unmarshal(data []byte, v any) error { return json.Unmarshal(data, v) }
func (jsonCodec) Name() string                       { return "json" }

func init() { encoding.RegisterCodec(jsonCodec{}) }

type CheckRequest struct {
	TrackID string `json:"track_id"`
}

type CheckResponse struct {
	Exists     bool     `json:"exists"`
	Published  bool     `json:"published"`
	Countries  []string `json:"countries"`
	ArtistIDs  []string `json:"artist_ids"`
	LabelID    string   `json:"label_id"`
	HLSPrefix  string   `json:"hls_prefix"`
	Qualities  []int32  `json:"qualities"`
	DurationMS int64    `json:"duration_ms"`
	Title      string   `json:"title"`
}

// RightsServer реализует сервис Catalog.
type RightsServer interface {
	Check(ctx context.Context, req *CheckRequest) (*CheckResponse, error)
}

const checkMethod = "/lyra.catalog.v1.Rights/Check"

var rightsDesc = grpc.ServiceDesc{
	ServiceName: "lyra.catalog.v1.Rights",
	HandlerType: (*RightsServer)(nil),
	Methods: []grpc.MethodDesc{{
		MethodName: "Check",
		Handler: func(srv any, ctx context.Context, dec func(any) error, _ grpc.UnaryServerInterceptor) (any, error) {
			in := new(CheckRequest)
			if err := dec(in); err != nil {
				return nil, err
			}
			return srv.(RightsServer).Check(ctx, in)
		},
	}},
	Streams:  []grpc.StreamDesc{},
	Metadata: "proto/catalog.proto",
}

func RegisterRights(s *grpc.Server, impl RightsServer) { s.RegisterService(&rightsDesc, impl) }

// RightsClient — клиент для Playback.
type RightsClient struct{ cc *grpc.ClientConn }

func DialRights(addr string) (*RightsClient, error) {
	cc, err := grpc.NewClient(addr,
		grpc.WithTransportCredentials(insecure.NewCredentials()),
		grpc.WithDefaultCallOptions(grpc.CallContentSubtype("json")),
	)
	if err != nil {
		return nil, err
	}
	return &RightsClient{cc: cc}, nil
}

func (c *RightsClient) Check(ctx context.Context, trackID string) (*CheckResponse, error) {
	out := new(CheckResponse)
	err := c.cc.Invoke(ctx, checkMethod, &CheckRequest{TrackID: trackID}, out)
	return out, err
}
