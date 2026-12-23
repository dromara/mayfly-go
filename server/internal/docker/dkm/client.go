package dkm

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"mayfly-go/internal/machine/mcm"
	"mayfly-go/pkg/gox"
	"mayfly-go/pkg/logx"
	"mayfly-go/pkg/pool"

	"github.com/docker/docker/api/types/container"
	"github.com/docker/docker/api/types/filters"
	"github.com/docker/docker/api/types/image"
	"github.com/docker/docker/api/types/network"
	"github.com/docker/docker/client"
	"github.com/gorilla/websocket"
	"github.com/spf13/cast"
)

var (
	poolGroup = pool.NewPoolGroup[*Client]()
)

const (
	DefaultServer = "unix:///var/run/docker.sock"
)

type ContainerServer struct {
	// Code 资源编码（连接池键与日志标识使用，不再暴露内部自增 id）
	Code string
	Addr string
}

type Client struct {
	Server       *ContainerServer
	DockerClient *client.Client
}

// Close 关闭 docker 客户端。
//
// 不摘空 DockerClient：docker 客户端的 Close 只关闭空闲连接、对象本身仍可使用，
// 与其它连接不同；此处只套上池层的关闭预算，避免未来底层的关闭行为变成阻塞时拖住整池回收
func (c *Client) Close() error {
	if c == nil || c.DockerClient == nil {
		return nil
	}
	if err := pool.BoundedClose(c.DockerClient.Close); err != nil {
		logx.Errorf("close docker client failed: %v", err)
		return err
	}
	return nil
}

func (c *Client) Ping() error {
	return c.PingContext(context.Background())
}

// PingContext 带上下文预算的连通性检查
func (c *Client) PingContext(ctx context.Context) error {
	if c == nil || c.DockerClient == nil {
		return fmt.Errorf("docker client is nil")
	}
	_, err := c.DockerClient.Ping(ctx)
	return err
}

// PoolKey 连接池键：资源 code + 连接配置指纹（修改名称/备注/自定义属性不改变指纹，不重建连接）
func PoolKey(code, fingerprint string) string {
	return "container:" + code + ":" + fingerprint
}

// GetCli 按 (code, fingerprint) 获取或创建 Docker 客户端连接池
func GetCli(ctx context.Context, code, fingerprint string, getServer func() (*ContainerServer, error)) (*Client, error) {
	p, err := poolGroup.GetCachePool(PoolKey(code, fingerprint), func(context.Context) (*Client, error) {
		server, err := getServer()
		if err != nil {
			return nil, err
		}
		return NewClient(server)
	})
	if err != nil {
		return nil, err
	}
	return p.Get(ctx)
}

// CloseResource 关闭资源全部指纹对应的连接池（配置变更/删除后回收旧池）
func CloseResource(code string) int {
	if code == "" {
		return 0
	}
	return poolGroup.CloseByPrefix("container:" + code + ":")
}

// NewClient new docker client
func NewClient(server *ContainerServer) (*Client, error) {
	if server == nil {
		return nil, fmt.Errorf("docker server is nil")
	}
	if server.Addr == "" {
		server.Addr = DefaultServer
	}
	cli, err := client.NewClientWithOpts(client.FromEnv, client.WithHost(server.Addr), client.WithAPIVersionNegotiation())
	if err != nil {
		return nil, err
	}

	return &Client{
		DockerClient: cli,
		Server:       server,
	}, nil
}

func (c Client) ContainerList() ([]container.Summary, error) {
	var (
		options container.ListOptions
	)
	options.All = true
	containers, err := c.DockerClient.ContainerList(context.Background(), options)
	if err != nil {
		return nil, err
	}
	return containers, nil
}

func (c Client) ContainerStats(containerID string) (container.StatsResponse, error) {
	var stats container.StatsResponse
	res, err := c.DockerClient.ContainerStats(context.Background(), containerID, false)
	if err != nil {
		return stats, err
	}

	defer res.Body.Close()
	body, err := io.ReadAll(res.Body)
	if err != nil {
		return stats, err
	}

	if err := json.Unmarshal(body, &stats); err != nil {
		return stats, err
	}

	return stats, nil
}

func (c Client) ContainerRestart(containerID string) error {
	return c.DockerClient.ContainerRestart(context.Background(), containerID, container.StopOptions{})
}

func (c Client) ContainerStop(containerID string) error {
	return c.DockerClient.ContainerStop(context.Background(), containerID, container.StopOptions{})
}

func (c Client) ContainerAttach(containerID string, wsConn *websocket.Conn, rows, cols int) error {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	// 创建exec配置（启用TTY）
	execID, err := c.DockerClient.ContainerExecCreate(ctx, containerID, container.ExecOptions{
		AttachStdin:  true,
		AttachStdout: true,
		AttachStderr: true,
		Tty:          true,
		Cmd:          []string{"/bin/bash"}, // 或指定其他shell
	})
	if err != nil {
		return err
	}

	hijackedResp, err := c.DockerClient.ContainerExecAttach(ctx, execID.ID, container.ExecAttachOptions{
		Tty:         true,
		ConsoleSize: &[2]uint{cast.ToUint(rows), cast.ToUint(cols)},
	})
	if err != nil {
		return err
	}
	defer hijackedResp.Close()

	wsConn.WriteMessage(websocket.TextMessage, []byte("\033[2J\033[3J\033[1;1H")) // 清屏

	// 转发容器输出到前端
	gox.Go(func() {
		buf := make([]byte, 1024)
		for {
			select {
			case <-ctx.Done():
				return
			default:
				n, err := hijackedResp.Reader.Read(buf)
				if err != nil {
					if err != io.EOF {
						logx.ErrorTrace("Read container output error:", err)
					}
					// 容器退出时主动关闭WebSocket
					wsConn.WriteMessage(websocket.CloseMessage, []byte{})
					cancel()
					return
				}
				wsConn.WriteMessage(websocket.TextMessage, buf[:n])
			}
		}
	})

	for {
		select {
		case <-ctx.Done():
			return nil
		default:
			_, input, err := wsConn.ReadMessage()
			if err != nil {
				if websocket.IsUnexpectedCloseError(err) {
					logx.Debug("WebSocket closed:", err)
				}
				return nil
			}

			// 解析消息
			msgObj, err := mcm.ParseMsg(input)
			if err != nil {
				wsConn.WriteMessage(websocket.TextMessage, []byte("failed to parse the message content..."))
				logx.Error("terminal message parsing failed: ", err)
				return nil
			}

			switch msgObj.Type {
			case mcm.MsgTypeResize:
				if msgObj.Cols > 0 && msgObj.Rows > 0 {
					if err := c.DockerClient.ContainerExecResize(ctx, execID.ID, container.ResizeOptions{
						Height: cast.ToUint(msgObj.Rows),
						Width:  cast.ToUint(msgObj.Cols),
					}); err != nil {
						logx.Debug("resize docker exec failed:", err)
					}
				}
			case mcm.MsgTypeData:
				data := []byte(msgObj.Msg)
				if _, err := hijackedResp.Conn.Write(data); err != nil {
					logx.ErrorTrace("write container input error:", err)
					return nil
				}
			case mcm.MsgTypePing:

			}
		}
	}
}

func (c Client) ContainerRemove(containerID string) error {
	return c.DockerClient.ContainerRemove(context.Background(), containerID, container.RemoveOptions{Force: true, RemoveVolumes: true})
}

func (c Client) ContainerInspect(containerID string) (container.InspectResponse, error) {
	return c.DockerClient.ContainerInspect(context.Background(), containerID)
}

func (c Client) ImageRemove(imageID string) error {
	if _, err := c.DockerClient.ImageRemove(context.Background(), imageID, image.RemoveOptions{Force: true}); err != nil {
		return err
	}
	return nil
}

func (c Client) ImageList() ([]image.Summary, error) {
	return c.DockerClient.ImageList(context.Background(), image.ListOptions{
		All: false,
	})
}

func (c Client) PullImage(imageName string, force bool) error {
	if !force {
		exist, err := c.CheckImageExist(imageName)
		if err != nil {
			return err
		}
		if exist {
			return nil
		}
	}
	if _, err := c.DockerClient.ImagePull(context.Background(), imageName, image.PullOptions{}); err != nil {
		return err
	}
	return nil
}

func (c Client) GetImageIDByName(imageName string) (string, error) {
	filter := filters.NewArgs()
	filter.Add("reference", imageName)
	list, err := c.DockerClient.ImageList(context.Background(), image.ListOptions{
		Filters: filter,
	})
	if err != nil {
		return "", err
	}
	if len(list) > 0 {
		return list[0].ID, nil
	}
	return "", nil
}

func (c Client) CheckImageExist(imageName string) (bool, error) {
	filter := filters.NewArgs()
	filter.Add("reference", imageName)
	list, err := c.DockerClient.ImageList(context.Background(), image.ListOptions{
		Filters: filter,
	})
	if err != nil {
		return false, err
	}
	return len(list) > 0, nil
}

func (c Client) CreateNetwork(name string) error {
	_, err := c.DockerClient.NetworkCreate(context.Background(), name, network.CreateOptions{
		Driver: "bridge",
	})
	return err
}

func (c Client) NetworkExist(name string) bool {
	var options network.ListOptions
	options.Filters = filters.NewArgs(filters.Arg("name", name))
	networks, err := c.DockerClient.NetworkList(context.Background(), options)
	if err != nil {
		return false
	}
	return len(networks) > 0
}
