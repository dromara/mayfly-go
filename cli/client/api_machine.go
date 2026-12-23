package client

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
)

// machineVariantSSH 机器文件操作使用的连接协议（服务端按 variant 区分 ssh/rdp/vnc）
const machineVariantSSH = "ssh"

// --- 机器相关 API ---

// ListMachines 获取机器列表（统一资源接口，type=machine）
func (c *ApiClient) ListMachines() (*PageResult, error) {
	return c.ListResources(ResourceTypeMachine)
}

// GetMachineStats 获取机器状态信息
func (c *ApiClient) GetMachineStats(machineCode string) (map[string]interface{}, error) {
	var result map[string]interface{}
	if err := c.Get(fmt.Sprintf("/machines/%s/stats", url.PathEscape(machineCode)), &result); err != nil {
		return nil, err
	}
	return result, nil
}

// GetMachineProcesses 获取进程列表
func (c *ApiClient) GetMachineProcesses(machineCode string) (interface{}, error) {
	var result interface{}
	if err := c.Get(fmt.Sprintf("/machines/%s/process", url.PathEscape(machineCode)), &result); err != nil {
		return nil, err
	}
	return result, nil
}

// RunMachineCmd 执行远程命令
func (c *ApiClient) RunMachineCmd(machineCode string, authCert, cmd string) (map[string]interface{}, error) {
	body := map[string]interface{}{
		"cmd": cmd,
	}
	var result map[string]interface{}
	path := fmt.Sprintf("/machines/%s/%s/run-cmd", url.PathEscape(machineCode), url.PathEscape(authCert))
	if err := c.Post(path, body, &result); err != nil {
		return nil, err
	}
	return result, nil
}

// GetMachineUsers 获取用户列表
func (c *ApiClient) GetMachineUsers(machineCode string) ([]interface{}, error) {
	var result []interface{}
	if err := c.Get(fmt.Sprintf("/machines/%s/users", url.PathEscape(machineCode)), &result); err != nil {
		return nil, err
	}
	return result, nil
}

// KillProcess 终止指定进程
func (c *ApiClient) KillProcess(machineCode string, pid int) error {
	path := fmt.Sprintf("/machines/%s/process?pid=%d", url.PathEscape(machineCode), pid)
	return c.request("DELETE", path, nil, nil)
}

// --- 机器文件操作 API ---

// fileOpPath 构建文件操作的 URL 路径（fileId=0 表示不依赖已保存的文件配置）
func fileOpPath(machineCode string, action string) string {
	return fmt.Sprintf("/machines/%s/files/0/%s", url.PathEscape(machineCode), action)
}

// fileOpQuery 构建文件操作的查询参数（MachineFileOp 绑定要求 machineCode/variant/authCertName）
func fileOpQuery(machineCode, authCert, filePath string) string {
	return fmt.Sprintf("machineCode=%s&variant=%s&authCertName=%s&path=%s",
		url.QueryEscape(machineCode), machineVariantSSH,
		url.QueryEscape(authCert), url.QueryEscape(filePath))
}

// fileOpBody 构建文件操作的 JSON 请求体公共字段（对应 dto.MachineFileOp）
func fileOpBody(machineCode, authCert string) map[string]interface{} {
	return map[string]interface{}{
		"machineCode":  machineCode,
		"variant":      machineVariantSSH,
		"authCertName": authCert,
	}
}

// ListDir 列出远程目录内容
func (c *ApiClient) ListDir(machineCode string, authCert, dirPath string) (interface{}, error) {
	path := fmt.Sprintf("%s?%s", fileOpPath(machineCode, "read-dir"), fileOpQuery(machineCode, authCert, dirPath))
	var result interface{}
	if err := c.Get(path, &result); err != nil {
		return nil, err
	}
	return result, nil
}

// ReadRemoteFile 读取远程文件内容（文件需小于 1MB）
func (c *ApiClient) ReadRemoteFile(machineCode string, authCert, filePath string) (string, error) {
	path := fmt.Sprintf("%s?%s", fileOpPath(machineCode, "read"), fileOpQuery(machineCode, authCert, filePath))
	var result string
	if err := c.Get(path, &result); err != nil {
		return "", err
	}
	return result, nil
}

// DownloadFile 下载远程文件（返回原始字节）
func (c *ApiClient) DownloadFile(machineCode string, authCert, filePath string) ([]byte, error) {
	path := fmt.Sprintf("%s?%s", fileOpPath(machineCode, "download"), fileOpQuery(machineCode, authCert, filePath))
	return c.getRaw(path)
}

// UploadFile 上传文件到远程机器
func (c *ApiClient) UploadFile(machineCode string, authCert, dirPath, filename string, content []byte) error {
	reqURL := fmt.Sprintf("%s/api%s?%s&filename=%s", c.baseURL,
		fileOpPath(machineCode, "upload"),
		fileOpQuery(machineCode, authCert, dirPath),
		url.QueryEscape(filename))

	req, err := http.NewRequest("POST", reqURL, bytes.NewReader(content))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/octet-stream")
	if c.token != "" {
		req.Header.Set("Authorization", "Bearer "+c.token)
	}

	resp, err := c.client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	respBody, err := io.ReadAll(resp.Body)
	if err != nil {
		return err
	}

	var envelope struct {
		Code int    `json:"code"`
		Msg  string `json:"msg"`
	}
	if err := json.Unmarshal(respBody, &envelope); err == nil && envelope.Code != 200 {
		return &BizError{Code: envelope.Code, Msg: envelope.Msg}
	}
	return nil
}

// WriteRemoteFile 写入远程文件内容
func (c *ApiClient) WriteRemoteFile(machineCode string, authCert, filePath, content string) error {
	body := fileOpBody(machineCode, authCert)
	body["path"] = filePath
	body["content"] = content
	return c.Post(fileOpPath(machineCode, "write"), body, nil)
}

// RemoveRemoteFile 删除远程文件/目录
func (c *ApiClient) RemoveRemoteFile(machineCode string, authCert string, paths []string) error {
	body := fileOpBody(machineCode, authCert)
	body["paths"] = paths
	return c.Post(fileOpPath(machineCode, "remove"), body, nil)
}

// CopyRemoteFile 复制远程文件
func (c *ApiClient) CopyRemoteFile(machineCode string, authCert, src, dst string) error {
	body := fileOpBody(machineCode, authCert)
	body["paths"] = []string{src}
	body["toPath"] = dst
	return c.Post(fileOpPath(machineCode, "cp"), body, nil)
}

// MoveRemoteFile 移动远程文件
func (c *ApiClient) MoveRemoteFile(machineCode string, authCert, src, dst string) error {
	body := fileOpBody(machineCode, authCert)
	body["paths"] = []string{src}
	body["toPath"] = dst
	return c.Post(fileOpPath(machineCode, "mv"), body, nil)
}

// RenameRemoteFile 重命名远程文件
func (c *ApiClient) RenameRemoteFile(machineCode string, authCert, path, newName string) error {
	body := fileOpBody(machineCode, authCert)
	body["path"] = path
	body["newname"] = newName
	return c.Post(fileOpPath(machineCode, "rename"), body, nil)
}

// CreateRemoteFile 创建远程文件或目录
func (c *ApiClient) CreateRemoteFile(machineCode string, authCert, path string, isDir bool) error {
	fileType := "file"
	if isDir {
		fileType = "dir"
	}
	body := fileOpBody(machineCode, authCert)
	body["path"] = path
	body["type"] = fileType
	return c.Post(fileOpPath(machineCode, "create-file"), body, nil)
}

// GetFileStat 获取远程文件状态信息
func (c *ApiClient) GetFileStat(machineCode string, authCert, filePath string) (interface{}, error) {
	path := fmt.Sprintf("%s?%s", fileOpPath(machineCode, "file-stat"), fileOpQuery(machineCode, authCert, filePath))
	var result interface{}
	if err := c.Get(path, &result); err != nil {
		return nil, err
	}
	return result, nil
}

// GetDirSize 获取远程目录大小
func (c *ApiClient) GetDirSize(machineCode string, authCert, dirPath string) (interface{}, error) {
	path := fmt.Sprintf("%s?%s", fileOpPath(machineCode, "dir-size"), fileOpQuery(machineCode, authCert, dirPath))
	var result interface{}
	if err := c.Get(path, &result); err != nil {
		return nil, err
	}
	return result, nil
}
