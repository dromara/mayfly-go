package mvm

import (
	"context"
	"fmt"
	"mayfly-go/internal/milvus/imsg"
	"mayfly-go/pkg/errorx"
	"net"
	"time"

	"github.com/milvus-io/milvus-proto/go-api/v2/milvuspb"
	"github.com/milvus-io/milvus/client/v2/milvusclient"
	"google.golang.org/grpc"
)

// MilvusInfo Milvus 连接信息
type MilvusInfo struct {
	Code                 string `json:"code"`
	Name                 string `json:"name"`
	Host                 string `json:"host"`
	ApiKey               string `json:"apiKey"`
	Username             string `json:"username"`
	Password             string `json:"password"`
	Database             string `json:"database"`
	SshTunnelMachineCode string `json:"sshTunnelMachineCode"`
	// Fingerprint 连接配置指纹：连接池键的一部分，修改名称/备注/自定义属性不改变指纹
	Fingerprint string `json:"-"`
}

func (mi *MilvusInfo) Conn() (*MilvusConn, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()

	cc := &milvusclient.ClientConfig{
		Address: mi.Host,
	}

	if mi.Username != "" && mi.Password != "" {
		cc.Username = mi.Username
		cc.Password = mi.Password
	}

	if mi.ApiKey != "" {
		cc.APIKey = mi.ApiKey
	}

	if mi.Database != "" {
		cc.DBName = mi.Database
	}

	// SSH 隧道（以机器 code 为身份，池键含连接配置指纹）
	var opts []grpc.DialOption
	if mi.SshTunnelMachineCode != "" {
		dialer := &MilvusSshDialer{machineCode: mi.SshTunnelMachineCode}
		opts = append(opts, grpc.WithContextDialer(func(ctx context.Context, address string) (net.Conn, error) {
			return dialer.DialContext(ctx, address)
		}))
	}

	cc.DialOptions = opts

	cli, err := milvusclient.New(ctx, cc)

	if err != nil {
		return nil, errorx.NewBizI(ctx, imsg.ErrClientCreateFailed, "err", err.Error())
	}

	// 测试连接并获取版本信息
	service := cli.GetService()
	r, err := service.GetVersion(ctx, &milvuspb.GetVersionRequest{})
	if err != nil {
		_ = cli.Close(ctx)
		return nil, fmt.Errorf("milvus 连接失败：%s", err)
	}
	err = handleRespStatus(r.GetStatus(), err)
	if err != nil {
		_ = cli.Close(ctx)
		return nil, fmt.Errorf("milvus 连接失败：%s", err)
	}

	return &MilvusConn{
		Code:    mi.Code,
		cli:     cli,
		info:    mi,
		Service: service,
		DbName:  mi.Database,
		Version: r.Version,
	}, nil

}
