package application

import (
	"context"
	"fmt"
	"io"
	"io/fs"
	"mayfly-go/internal/machine/application/dto"
	"mayfly-go/internal/machine/config"
	"mayfly-go/internal/machine/domain/entity"
	"mayfly-go/internal/machine/domain/repository"
	"mayfly-go/internal/machine/mcm"
	"mayfly-go/pkg/base"
	"mayfly-go/pkg/contextx"
	"mayfly-go/pkg/errorx"
	"mayfly-go/pkg/logx"
	"mayfly-go/pkg/model"
	"mayfly-go/pkg/utils/bytex"
	"os"
	"path/filepath"
	"strings"

	"github.com/pkg/sftp"
)

// shellQuote 将参数用单引号包裹并转义内部单引号，防止命令注入
func shellQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", "'\"'\"'") + "'"
}

// validateRdpPath 校验 RDP 文件路径，防止路径穿越
func validateRdpFilePath(basePath, userPath string) (string, error) {
	cleanPath := filepath.Clean(userPath)
	// 禁止路径穿越
	if strings.Contains(cleanPath, "..") {
		return "", errorx.NewBiz("invalid path: path traversal is not allowed")
	}
	return filepath.Join(basePath, cleanPath), nil
}

type MachineFile interface {
	base.App[*entity.MachineFile]

	// 分页获取机器文件信息列表
	GetPageList(ctx context.Context, condition *entity.MachineFile, pageParam model.PageParam, orderBy ...string) (*model.PageResult[*entity.MachineFile], error)

	// 根据条件获取
	GetMachineFile(ctx context.Context, condition *entity.MachineFile, cols ...string) error

	Save(ctx context.Context, entity *entity.MachineFile) error

	// 获取机器cli
	GetMachineCli(ctx context.Context, authCertCode string) (*mcm.Cli, error)

	GetRdpFilePath(ctx context.Context, ua *model.LoginAccount, path string) string

	/**  sftp 相关操作 **/

	// 创建目录
	MkDir(ctx context.Context, opParam *dto.MachineFileOp) (*mcm.MachineInfo, error)

	// 创建文件
	CreateFile(ctx context.Context, opParam *dto.MachineFileOp) (*mcm.MachineInfo, error)

	// 读取目录
	ReadDir(ctx context.Context, opParam *dto.MachineFileOp) ([]fs.FileInfo, error)

	// 获取指定目录内容大小
	GetDirSize(ctx context.Context, opParam *dto.MachineFileOp) (string, error)

	// 获取文件stat
	FileStat(ctx context.Context, opParam *dto.MachineFileOp) (string, error)

	// 读取文件内容
	ReadFile(ctx context.Context, opParam *dto.MachineFileOp) (*sftp.File, *mcm.MachineInfo, error)

	// 写文件
	WriteFileContent(ctx context.Context, opParam *dto.MachineFileOp, content []byte) (*mcm.MachineInfo, error)

	// 文件上传
	UploadFile(ctx context.Context, opParam *dto.MachineFileOp, filename string, reader io.Reader) (int64, *mcm.MachineInfo, error)

	// 移除文件
	RemoveFile(ctx context.Context, opParam *dto.MachineFileOp, path ...string) (*mcm.MachineInfo, error)

	Copy(ctx context.Context, opParam *dto.MachineFileOp, toPath string, path ...string) (*mcm.MachineInfo, error)

	Mv(ctx context.Context, opParam *dto.MachineFileOp, toPath string, path ...string) (*mcm.MachineInfo, error)

	Rename(ctx context.Context, opParam *dto.MachineFileOp, newname string) (*mcm.MachineInfo, error)
}

type machineFileAppImpl struct {
	base.AppImpl[*entity.MachineFile, repository.MachineFile]

	machineApp Machine `inject:"T"`
}

var _ MachineFile = (*machineFileAppImpl)(nil)

// 分页获取机器文件配置信息列表
func (m *machineFileAppImpl) GetPageList(ctx context.Context, condition *entity.MachineFile, pageParam model.PageParam, orderBy ...string) (*model.PageResult[*entity.MachineFile], error) {
	return m.GetRepo().GetPageList(ctx, condition, pageParam, orderBy...)
}

// 根据条件获取
func (m *machineFileAppImpl) GetMachineFile(ctx context.Context, condition *entity.MachineFile, cols ...string) error {
	return m.GetByCond(ctx, model.NewModelCond(condition).Columns(cols...))
}

// 保存机器文件配置
func (m *machineFileAppImpl) Save(ctx context.Context, mf *entity.MachineFile) error {
	if _, err := m.machineApp.GetLiveByCode(ctx, mf.MachineCode); err != nil {
		return err
	}

	if mf.Id != 0 {
		return m.UpdateById(ctx, mf)
	}

	return m.Insert(ctx, mf)
}

func (m *machineFileAppImpl) ReadDir(ctx context.Context, opParam *dto.MachineFileOp) ([]fs.FileInfo, error) {
	path := opParam.Path
	if !strings.HasSuffix(path, "/") {
		path = path + "/"
	}

	// 如果是rdp，则直接读取本地文件
	if opParam.Variant == entity.MachineVariantRdp {
		path = m.GetRdpFilePath(ctx, contextx.GetLoginAccount(ctx), path)
		dirs, err := os.ReadDir(path)
		if err != nil {
			return nil, err
		}
		infos := make([]fs.FileInfo, 0, len(dirs))
		for _, entry := range dirs {
			fi, err := entry.Info()
			if err != nil {
				return nil, err
			}
			infos = append(infos, fi)
		}
		return infos, nil
	}

	_, sftpCli, err := m.GetMachineSftpCli(ctx, opParam)
	if err != nil {
		return nil, err
	}
	return sftpCli.ReadDir(path)
}

func (m *machineFileAppImpl) GetDirSize(ctx context.Context, opParam *dto.MachineFileOp) (string, error) {
	path := opParam.Path

	if opParam.Variant == entity.MachineVariantRdp {
		dirPath := m.GetRdpFilePath(ctx, contextx.GetLoginAccount(ctx), path)

		// 递归计算目录下文件大小
		var totalSize int64
		err := filepath.Walk(dirPath, func(path string, info os.FileInfo, err error) error {
			if err != nil {
				return err
			}
			if info.IsDir() {
				return nil
			}
			// 忽略目录本身
			if path != dirPath {
				totalSize += info.Size()
			}
			return nil
		})
		if err != nil {
			return "", err
		}

		return bytex.FormatSize(totalSize), nil
	}

	mcli, err := m.GetMachineCli(ctx, opParam.AuthCertCode)
	if err != nil {
		return "", err
	}

	cmd := fmt.Sprintf("du -sh %s", shellQuote(path))
	if _, cmdErr := CheckMachineCmd(ctx, mcli.Info.CodePath, cmd); cmdErr != nil {
		return "", cmdErr
	}
	res, err := mcli.Run(cmd)
	if err != nil {
		// 若存在目录为空，则可能会返回如下内容。最后一行即为真正目录内容所占磁盘空间大小
		//du: cannot access ‘/proc/19087/fd/3’: No such file or directory\n
		//du: cannot access ‘/proc/19087/fdinfo/3’: No such file or directory\n
		//18G     /\n
		if res == "" {
			return "", errorx.NewBizf("failed to get directory size: %s", err.Error())
		}
		strs := strings.Split(res, "\n")
		res = strs[len(strs)-2]

		if !strings.Contains(res, "\t") {
			return "", errorx.NewBiz(res)
		}
	}
	// 返回 32K\t/tmp\n
	return strings.Split(res, "\t")[0], nil
}

func (m *machineFileAppImpl) FileStat(ctx context.Context, opParam *dto.MachineFileOp) (string, error) {
	path := opParam.Path
	if opParam.Variant == entity.MachineVariantRdp {
		path = m.GetRdpFilePath(ctx, contextx.GetLoginAccount(ctx), path)
		stat, err := os.Stat(path)
		return fmt.Sprintf("%v", stat), err
	}

	mcli, err := m.GetMachineCli(ctx, opParam.AuthCertCode)
	if err != nil {
		return "", err
	}

	cmd := fmt.Sprintf("stat -L %s", shellQuote(path))
	if _, cmdErr := CheckMachineCmd(ctx, mcli.Info.CodePath, cmd); cmdErr != nil {
		return "", cmdErr
	}
	return mcli.Run(cmd)
}

func (m *machineFileAppImpl) MkDir(ctx context.Context, opParam *dto.MachineFileOp) (*mcm.MachineInfo, error) {
	path := opParam.Path
	if !strings.HasSuffix(path, "/") {
		path = path + "/"
	}

	if opParam.Variant == entity.MachineVariantRdp {
		path = m.GetRdpFilePath(ctx, contextx.GetLoginAccount(ctx), path)
		if err := os.MkdirAll(path, os.ModePerm); err != nil {
			return nil, fmt.Errorf("create directory failed: %w", err)
		}
		return &mcm.MachineInfo{Name: opParam.AuthCertCode, Ip: opParam.AuthCertCode}, nil
	}

	mi, sftpCli, err := m.GetMachineSftpCli(ctx, opParam)
	if err != nil {
		return nil, err
	}

	return mi, sftpCli.MkdirAll(path)
}

func (m *machineFileAppImpl) CreateFile(ctx context.Context, opParam *dto.MachineFileOp) (*mcm.MachineInfo, error) {
	path := opParam.Path
	if opParam.Variant == entity.MachineVariantRdp {
		path = m.GetRdpFilePath(ctx, contextx.GetLoginAccount(ctx), path)
		file, err := os.Create(path)
		if err != nil {
			return nil, err
		}
		defer file.Close()
		return &mcm.MachineInfo{Name: opParam.AuthCertCode, Ip: opParam.AuthCertCode}, err
	}

	mi, sftpCli, err := m.GetMachineSftpCli(ctx, opParam)
	if err != nil {
		return nil, err
	}
	file, err := sftpCli.Create(path)
	if err != nil {
		return nil, errorx.NewBizf("failed to create file: %s", err.Error())
	}
	defer file.Close()
	return mi, err
}

func (m *machineFileAppImpl) ReadFile(ctx context.Context, opParam *dto.MachineFileOp) (*sftp.File, *mcm.MachineInfo, error) {
	mi, sftpCli, err := m.GetMachineSftpCli(ctx, opParam)
	if err != nil {
		return nil, nil, err
	}

	// 读取文件内容
	fc, err := sftpCli.Open(opParam.Path)
	return fc, mi, err
}

// 写文件内容
func (m *machineFileAppImpl) WriteFileContent(ctx context.Context, opParam *dto.MachineFileOp, content []byte) (*mcm.MachineInfo, error) {
	path := opParam.Path
	if opParam.Variant == entity.MachineVariantRdp {
		path = m.GetRdpFilePath(ctx, contextx.GetLoginAccount(ctx), path)
		file, err := os.Create(path)
		if err != nil {
			return nil, err
		}
		defer file.Close()
		if _, err := file.Write(content); err != nil {
			return nil, fmt.Errorf("write file failed: %w", err)
		}
		return &mcm.MachineInfo{Name: opParam.AuthCertCode, Ip: opParam.AuthCertCode}, nil
	}

	mi, sftpCli, err := m.GetMachineSftpCli(ctx, opParam)
	if err != nil {
		return nil, err
	}

	f, err := sftpCli.OpenFile(path, os.O_RDWR|os.O_APPEND|os.O_TRUNC)
	if err != nil {
		return mi, err
	}

	defer f.Close()
	if _, err := f.Write(content); err != nil {
		return mi, err
	}
	return mi, err
}

// uploadLocalFile 把 reader 写入服务端本地目录（RDP 协议的文件上传落在本机磁盘）。
//
// 返回值必须是真实写入字节数：传输中途失败时，前端终态事件要展示已落盘的部分，
// 而不是 0（旧实现丢弃 io.Copy 的返回值，会让失败通知显示「已上传 0 B」）。
func uploadLocalFile(dir, filename string, reader io.Reader) (int64, error) {
	if err := os.MkdirAll(dir, 0755); err != nil {
		return 0, fmt.Errorf("create dir error: %w", err)
	}

	// filename 来自请求参数，必须限制在目标目录内：否则 `../..` 可写到任意路径
	target := filepath.Join(dir, filepath.Clean(filename))
	base := filepath.Clean(dir)
	baseWithSep := base
	if !strings.HasSuffix(baseWithSep, string(os.PathSeparator)) {
		baseWithSep += string(os.PathSeparator)
	}
	if !strings.HasPrefix(target, baseWithSep) {
		return 0, fmt.Errorf("invalid filename: %s", filename)
	}

	file, err := os.Create(target)
	if err != nil {
		return 0, err
	}
	defer file.Close()

	written, err := io.Copy(file, reader)
	if err != nil {
		return written, fmt.Errorf("copy file error: %w", err)
	}
	return written, nil
}

// 上传文件
func (m *machineFileAppImpl) UploadFile(ctx context.Context, opParam *dto.MachineFileOp, filename string, reader io.Reader) (int64, *mcm.MachineInfo, error) {
	path := opParam.Path
	if !strings.HasSuffix(path, "/") {
		path = path + "/"
	}

	if opParam.Variant == entity.MachineVariantRdp {
		written, err := uploadLocalFile(m.GetRdpFilePath(ctx, contextx.GetLoginAccount(ctx), path), filename, reader)
		if err != nil {
			return written, nil, err
		}
		return written, &mcm.MachineInfo{Name: opParam.AuthCertCode, Ip: opParam.AuthCertCode}, nil
	}

	mi, sftpCli, err := m.GetMachineSftpCli(ctx, opParam)
	if err != nil {
		return 0, nil, err
	}

	// 确保目录存在（文件夹上传时需要自动创建子目录）
	if err := sftpCli.MkdirAll(path); err != nil {
		return 0, mi, fmt.Errorf("create dir error: %w", err)
	}

	createfile, err := sftpCli.Create(path + filename)
	if err != nil {
		return 0, mi, err
	}
	defer createfile.Close()

	written, err := io.Copy(createfile, reader)
	if err != nil {
		return 0, mi, fmt.Errorf("copy file error: %w", err)
	}
	return written, mi, err
}

// 删除文件
func (m *machineFileAppImpl) RemoveFile(ctx context.Context, opParam *dto.MachineFileOp, path ...string) (*mcm.MachineInfo, error) {
	if opParam.Variant == entity.MachineVariantRdp {
		for _, pt := range path {
			pt = m.GetRdpFilePath(ctx, contextx.GetLoginAccount(ctx), pt)
			if err := os.RemoveAll(pt); err != nil {
				return nil, fmt.Errorf("remove file failed: %w", err)
			}
		}
		return nil, nil
	}

	mcli, err := m.GetMachineCli(ctx, opParam.AuthCertCode)
	if err != nil {
		return nil, err
	}

	minfo := mcli.Info

	// 优先使用命令删除（速度快），sftp需要递归遍历删除子文件等
	cmd := fmt.Sprintf("rm -rf %s", quotedShellPaths(path))
	if _, cmdErr := CheckMachineCmd(ctx, minfo.CodePath, cmd); cmdErr != nil {
		return nil, cmdErr
	}
	res, err := mcli.Run(cmd)
	if err == nil {
		return minfo, nil
	}
	logx.Errorf("failed to delete the file using the command rm: %s", res)

	sftpCli, err := mcli.GetSftpCli()
	if err != nil {
		return minfo, err
	}

	for _, p := range path {
		err = sftpCli.RemoveAll(p)
		if err != nil {
			break
		}
	}
	return minfo, err
}

// quotedShellPaths 将路径列表逐个做 shell 引用后用空格连接（文件操作命令共用）。
func quotedShellPaths(path []string) string {
	quoted := make([]string, len(path))
	for i, p := range path {
		quoted[i] = shellQuote(p)
	}
	return strings.Join(quoted, " ")
}

// runCheckedFileCmd 过命令检查后在目标机器执行文件操作命令，返回命令输出；命令检查失败直接返回错误。
func runCheckedFileCmd(ctx context.Context, mcli *mcm.Cli, cmd string) (string, error) {
	if _, cmdErr := CheckMachineCmd(ctx, mcli.Info.CodePath, cmd); cmdErr != nil {
		return "", cmdErr
	}
	return mcli.Run(cmd)
}

func (m *machineFileAppImpl) Copy(ctx context.Context, opParam *dto.MachineFileOp, toPath string, path ...string) (*mcm.MachineInfo, error) {
	if opParam.Variant == entity.MachineVariantRdp {
		for _, pt := range path {
			srcPath := m.GetRdpFilePath(ctx, contextx.GetLoginAccount(ctx), pt)
			targetPath := m.GetRdpFilePath(ctx, contextx.GetLoginAccount(ctx), toPath+pt)

			// 打开源文件
			srcFile, err := os.Open(srcPath)
			if err != nil {
				logx.Errorf("error opening source file: %v", err)
				return nil, err
			}
			// 创建目标文件
			destFile, err := os.Create(targetPath)
			if err != nil {
				_ = srcFile.Close()
				logx.Errorf("error creating destination file: %v", err)
				return nil, err
			}
			_, copyErr := io.Copy(destFile, srcFile)
			srcCloseErr := srcFile.Close()
			destCloseErr := destFile.Close()
			if copyErr != nil {
				return nil, fmt.Errorf("copy file failed: %w", copyErr)
			}
			if destCloseErr != nil {
				return nil, fmt.Errorf("close destination file failed: %w", destCloseErr)
			}
			if srcCloseErr != nil {
				return nil, fmt.Errorf("close source file failed: %w", srcCloseErr)
			}
		}
		return nil, nil
	}

	mcli, err := m.GetMachineCli(ctx, opParam.AuthCertCode)
	if err != nil {
		return nil, err
	}

	mi := mcli.Info
	cmd := fmt.Sprintf("cp -r %s %s", quotedShellPaths(path), shellQuote(toPath))
	res, err := runCheckedFileCmd(ctx, mcli, cmd)
	if err != nil {
		return mi, errorx.NewBiz(res)
	}
	return mi, nil
}

func (m *machineFileAppImpl) Mv(ctx context.Context, opParam *dto.MachineFileOp, toPath string, path ...string) (*mcm.MachineInfo, error) {
	if opParam.Variant == entity.MachineVariantRdp {
		for _, pt := range path {
			// 获取文件名
			filename := filepath.Base(pt)
			if !strings.HasSuffix(toPath, "/") {
				toPath += "/"
			}

			srcPath := m.GetRdpFilePath(ctx, contextx.GetLoginAccount(ctx), pt)
			targetPath := m.GetRdpFilePath(ctx, contextx.GetLoginAccount(ctx), toPath+filename)
			if err := os.Rename(srcPath, targetPath); err != nil {
				return nil, fmt.Errorf("rename file failed: %w", err)
			}
		}
		return nil, nil
	}

	mcli, err := m.GetMachineCli(ctx, opParam.AuthCertCode)
	if err != nil {
		return nil, err
	}

	mi := mcli.Info
	cmd := fmt.Sprintf("mv %s %s", quotedShellPaths(path), shellQuote(toPath))
	res, err := runCheckedFileCmd(ctx, mcli, cmd)
	if err != nil {
		return mi, errorx.NewBiz(res)
	}
	return mi, nil
}

func (m *machineFileAppImpl) Rename(ctx context.Context, opParam *dto.MachineFileOp, newname string) (*mcm.MachineInfo, error) {
	oldname := opParam.Path
	if opParam.Variant == entity.MachineVariantRdp {
		oldname = m.GetRdpFilePath(ctx, contextx.GetLoginAccount(ctx), oldname)
		newname = m.GetRdpFilePath(ctx, contextx.GetLoginAccount(ctx), newname)
		return nil, os.Rename(oldname, newname)
	}

	mi, sftpCli, err := m.GetMachineSftpCli(ctx, opParam)
	if err != nil {
		return nil, err
	}
	return mi, sftpCli.Rename(oldname, newname)
}

// 获取文件机器cli
func (m *machineFileAppImpl) GetMachineCli(ctx context.Context, authCertCode string) (*mcm.Cli, error) {
	return m.machineApp.GetCliByAc(ctx, authCertCode)
}

// 获取文件机器 sftp cli
func (m *machineFileAppImpl) GetMachineSftpCli(ctx context.Context, opParam *dto.MachineFileOp) (*mcm.MachineInfo, *sftp.Client, error) {
	mcli, err := m.GetMachineCli(ctx, opParam.AuthCertCode)
	if err != nil {
		return nil, nil, err
	}

	sftpCli, err := mcli.GetSftpCli()
	if err != nil {
		return nil, nil, err
	}

	return mcli.Info, sftpCli, nil
}

func (m *machineFileAppImpl) GetRdpFilePath(ctx context.Context, ua *model.LoginAccount, path string) string {
	basePath := fmt.Sprintf("%s/%s", config.GetMachine(ctx).GuacdFilePath, ua.Username)
	result, err := validateRdpFilePath(basePath, path)
	if err != nil {
		// 路径穿越时返回安全的默认路径（用户目录）
		return basePath
	}
	return result
}
