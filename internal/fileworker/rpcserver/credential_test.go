package rpcserver

import (
	"context"
	"testing"

	pb "xuantong/sdk/proto"
)

// TestCredBucketRefusedByDataPlane 断言凭据分区对一切数据面凭证关闭：
// 被控端面（GrantTransfer）与操作员面（GrantOperatorAccess）都拒绝，
// 任何角色（含 admin）也不例外——凭据只经控制面 RPC 读写。
func TestCredBucketRefusedByDataPlane(t *testing.T) {
	s, st := newTestServer(t)
	ctx := context.Background()
	seedObject(t, st, "cred", "cred-1")

	// 被控端面：拉取与推送都拒绝。
	for _, dir := range []pb.TransferDirection{
		pb.TransferDirection_TRANSFER_PULL,
		pb.TransferDirection_TRANSFER_PUSH,
	} {
		rsp, err := s.GrantTransfer(ctx, &pb.GrantTransferReq{
			Direction: dir, Bucket: "cred", ObjectKey: "cred-1",
		})
		if err != nil {
			t.Fatalf("GrantTransfer 返回错误：%v", err)
		}
		if rsp.Ok {
			t.Fatalf("凭据分区不应签发被控端凭证（方向 %v）", dir)
		}
		if rsp.Credential != "" {
			t.Fatal("被拒时不应返回凭据")
		}
	}

	// 操作员面：拉取与上传都拒绝，admin 也不例外。
	for _, dir := range []pb.TransferDirection{
		pb.TransferDirection_TRANSFER_PULL,
		pb.TransferDirection_TRANSFER_PUSH,
	} {
		for _, role := range []string{"admin", "operator"} {
			rsp, err := s.GrantOperatorAccess(ctx, &pb.GrantOperatorAccessReq{
				Bucket: "cred", Direction: dir, Role: role, Username: "bob",
				ObjectKey: "cred-1", Filename: "c.bin",
			})
			if err != nil {
				t.Fatalf("GrantOperatorAccess 返回错误：%v", err)
			}
			if rsp.Ok {
				t.Fatalf("凭据分区不应签发操作员凭证（角色 %s 方向 %v）", role, dir)
			}
			if rsp.Credential != "" {
				t.Fatal("被拒时不应返回凭据")
			}
		}
	}
}

// TestCredBucketNotInGrantWhitelist 断言凭据分区不在授权白名单里：
// 即使调用方绕过 operatorPolicy，签发入口也不认这个分区。
func TestCredBucketNotInGrantWhitelist(t *testing.T) {
	if pushableBucket("cred") {
		t.Fatal("凭据分区不应出现在推送授权白名单")
	}
	if pullableBucket("cred") {
		t.Fatal("凭据分区不应出现在拉取授权白名单")
	}
}
