package api

import (
	"context"
	"fmt"
	"io"
	"io/fs"
	"mayfly-go/internal/machine/api/form"
	"mayfly-go/internal/machine/api/vo"
	"mayfly-go/internal/machine/application"
	"mayfly-go/internal/machine/application/dto"
	"mayfly-go/internal/machine/config"
	"mayfly-go/internal/machine/domain/entity"
	"mayfly-go/internal/machine/imsg"
	"mayfly-go/internal/machine/mcm"
	msgdto "mayfly-go/internal/msg/application/dto"
	"mayfly-go/internal/pkg/event"
	"mayfly-go/pkg/biz"
	"mayfly-go/pkg/contextx"
	"mayfly-go/pkg/errorx"
	"mayfly-go/pkg/global"
	"mayfly-go/pkg/logx"
	"mayfly-go/pkg/model"
	"mayfly-go/pkg/req"
	"mayfly-go/pkg/utils/collx"
	"mayfly-go/pkg/utils/timex"
	"net/http"
	"os"
	"sort"
	"strings"
	"time"

	"github.com/spf13/cast"

	"github.com/pkg/sftp"
)

type MachineFile struct {
	machineFileApp application.MachineFile   `inject:"T"`
	machineApp     application.Machine       `inject:"T"`
	machineAccess  application.MachineAccess `inject:"T"`
}

func (mf *MachineFile) ReqConfs() *req.Confs {
	reqs := [...]*req.Conf{
		// 获取指定机器文件列表
		req.NewGet(":machineCode/files", mf.MachineFiles).RequiredPermissionCode("machine:file"),

		req.NewPost(":machineCode/files", mf.SaveMachineFiles).Log(req.NewLogSaveI(imsg.LogMachineFileConfSave)).RequiredPermissionCode("machine:file:add"),

		req.NewDelete(":machineCode/files/:fileId", mf.DeleteFile).Log(req.NewLogSaveI(imsg.LogMachineFileConfDelete)).RequiredPermissionCode("machine:file:del"),

		req.NewGet(":machineCode/files/:fileId/read", mf.ReadFileContent).Log(req.NewLogSaveI(imsg.LogMachineFileRead)).RequiredPermissionCode("machine:file"),

		req.NewGet(":machineCode/files/:fileId/download", mf.DownloadFile).NoRes().Log(req.NewLogSaveI(imsg.LogMachineFileDownload)).RequiredPermissionCode("machine:file"),

		req.NewGet(":machineCode/files/:fileId/read-dir", mf.GetDirEntry).RequiredPermissionCode("machine:file"),

		req.NewGet(":machineCode/files/:fileId/dir-size", mf.GetDirSize).RequiredPermissionCode("machine:file"),

		req.NewGet(":machineCode/files/:fileId/file-stat", mf.GetFileStat).RequiredPermissionCode("machine:file"),

		req.NewPost(":machineCode/files/:fileId/write", mf.WriteFileContent).Log(req.NewLogSaveI(imsg.LogMachineFileModify)).RequiredPermissionCode("machine:file:write"),

		req.NewPost(":machineCode/files/:fileId/create-file", mf.CreateFile).Log(req.NewLogSaveI(imsg.LogMachineFileCreate)).RequiredPermissionCode("machine:file:write"),

		req.NewPost(":machineCode/files/:fileId/upload", mf.UploadFile).Log(req.NewLogSaveI(imsg.LogMachineFileUpload)).RequiredPermissionCode("machine:file:upload"),

		req.NewPost(":machineCode/files/:fileId/remove", mf.RemoveFile).Log(req.NewLogSaveI(imsg.LogMachineFileDelete)).RequiredPermissionCode("machine:file:rm"),

		req.NewPost(":machineCode/files/:fileId/cp", mf.CopyFile).Log(req.NewLogSaveI(imsg.LogMachineFileCopy)).RequiredPermissionCode("machine:file:rm"),

		req.NewPost(":machineCode/files/:fileId/mv", mf.MvFile).Log(req.NewLogSaveI(imsg.LogMachineFileMove)).RequiredPermissionCode("machine:file:rm"),

		req.NewPost(":machineCode/files/:fileId/rename", mf.Rename).Log(req.NewLogSaveI(imsg.LogMachineFileRename)).RequiredPermissionCode("machine:file:write"),
	}

	return req.NewConfs("machines", reqs[:]...)
}

const (
	file          = "-"
	dir           = "d"
	link          = "l"
	max_read_size = 1 * 1024 * 1024
)

// progressReader 用于 HTTP 上传时推送进度
type progressReader struct {
	reader     io.Reader
	readSize   int64
	onProgress func(readSize int64) // 进度回调函数
	lastNotify time.Time            // 上次发送通知的时间
}

func (r *progressReader) Read(p []byte) (n int, err error) {
	// 直接调用底层 Read，不创建 goroutine
	n, err = r.reader.Read(p)

	if n > 0 {
		r.readSize += int64(n)

		// 如果有回调函数，检查是否需要发送进度通知
		// 首次立即通知 + 之后每1秒通知一次（确保小文件也能收到通知）
		if r.onProgress != nil {
			now := time.Now()
			// lastNotify 为零值表示首次读取，立即发送通知
			if r.lastNotify.IsZero() || now.Sub(r.lastNotify) >= time.Second {
				r.lastNotify = now
				r.onProgress(r.readSize)
			}
		}
	}

	return n, err
}

// limitUploadBody 返回可直接读取的上传 body，并保证「超过大小上限」在读取前或读取中被拦住。
//
// 已知长度（浏览器上传 File 的常规情况）时，上限已在读取前用 Content-Length 比对过，直接原样返回；
// 长度未知（chunked 请求）时无法预判，只能用 MaxBytesReader 在读时限流，
// 此时超限会以 *http.MaxBytesError 的形式从 Read 返回，由上层转成上传失败。
func limitUploadBody(writer http.ResponseWriter, body io.ReadCloser, contentLength, maxSize int64) io.ReadCloser {
	if contentLength >= 0 {
		return body
	}
	return http.MaxBytesReader(writer, body, maxSize)
}

// resolveUploadOutcome 统一判定上传结果，返回最终错误（nil 表示成功）。
//
// 两类「HTTP 200 但实际失败」必须显式覆盖：
// 1. 应用层返回错误：SFTP 建文件/写入失败、读 body 中断、超限等；
// 2. 已知长度但实际写入字节数不足：客户端中断或连接提前关闭，旧实现会当成功返回。
// 长度未知（chunked）时无法比对字节数，只能以应用层错误为准。
func resolveUploadOutcome(uploadedSize, contentLength int64, knownContentLength bool, err error) error {
	if err != nil {
		return err
	}
	if knownContentLength && uploadedSize < contentLength {
		return fmt.Errorf("file upload canceled: wrote %d of %d bytes", uploadedSize, contentLength)
	}
	return nil
}

// buildUploadProgressEvent 构造一条上传进度事件。
//
// 每次都返回全新的 Params map 与事件指针：事件订阅在独立 goroutine 里异步消费并持有
// Params 的引用，复用同一个 map 改写再多次 Publish 会造成跨 goroutine 数据竞争
// （表现为进度乱序、终态被覆盖，极端情况直接 fatal）。
func buildUploadProgressEvent(
	tmplChannel *msgdto.MsgTmplChannel,
	baseParams collx.M,
	receiverIds []uint64,
	status string,
	uploadedSize int64,
) *msgdto.MsgTmplSendEvent {
	params := collx.CopyM(baseParams)
	params["uploadedSize"] = uploadedSize
	params["status"] = status
	params["timestamp"] = time.Now().UnixMilli()
	return &msgdto.MsgTmplSendEvent{
		TmplChannel: tmplChannel,
		Params:      params,
		ReceiverIds: receiverIds,
	}
}

func (m *MachineFile) MachineFiles(rc *req.Ctx) {
	condition := &entity.MachineFile{MachineCode: GetMachineCode(rc)}
	biz.ErrIsNil(m.machineAccess.CheckByCode(rc.MetaCtx, condition.MachineCode))
	res, err := m.machineFileApp.GetPageList(rc.MetaCtx, condition, rc.GetPageParam())
	biz.ErrIsNil(err)
	rc.ResData = model.PageResultConv[*entity.MachineFile, *vo.MachineFileVO](res)
}

func (m *MachineFile) SaveMachineFiles(rc *req.Ctx) {
	fileForm, machineFile := rc.BindJsonAndCopyTo[form.MachineFileForm, entity.MachineFile]()

	rc.ReqParam = fileForm
	if machineFile.Id != 0 {
		old := &entity.MachineFile{Id: machineFile.Id}
		biz.ErrIsNil(m.machineFileApp.GetMachineFile(rc.MetaCtx, old), "file configuration not found")
		biz.ErrIsNil(m.machineAccess.CheckByCode(rc.MetaCtx, old.MachineCode))
		biz.IsTrue(old.MachineCode == machineFile.MachineCode, "file configuration machine cannot be changed")
	}
	biz.ErrIsNil(m.machineAccess.CheckByCode(rc.MetaCtx, machineFile.MachineCode))
	biz.ErrIsNil(m.machineFileApp.Save(rc.MetaCtx, machineFile))
}

func (m *MachineFile) DeleteFile(rc *req.Ctx) {
	fileEntity := &entity.MachineFile{Id: GetMachineFileId(rc)}
	biz.ErrIsNil(m.machineFileApp.GetMachineFile(rc.MetaCtx, fileEntity))
	biz.ErrIsNil(m.machineAccess.CheckByCode(rc.MetaCtx, fileEntity.MachineCode))
	biz.ErrIsNil(m.machineFileApp.DeleteById(rc.MetaCtx, GetMachineFileId(rc)))
}

/***      sftp相关操作      */

func (m *MachineFile) authorizeFileOp(ctx context.Context, machineCode string, opForm *dto.MachineFileOp) error {
	if err := m.machineAccess.CheckByAc(ctx, opForm.AuthCertCode); err != nil {
		return err
	}
	machine, err := m.machineApp.ToMachineInfoByAc(ctx, opForm.AuthCertCode)
	if err != nil {
		return err
	}
	if machine.Code != machineCode {
		return errorx.NewBiz("the authorization credential does not belong to the target machine")
	}
	return nil
}

func (m *MachineFile) CreateFile(rc *req.Ctx) {
	opForm := rc.BindJson[form.CreateFileForm]()
	biz.ErrIsNil(m.authorizeFileOp(rc.MetaCtx, GetMachineCode(rc), opForm.MachineFileOp))
	path := opForm.Path

	attrs := collx.Kvs("path", path)
	var mi *mcm.MachineInfo
	var err error
	if opForm.Type == dir {
		attrs["type"] = "Folder"
		mi, err = m.machineFileApp.MkDir(rc.MetaCtx, opForm.MachineFileOp)
	} else {
		attrs["type"] = "File"
		mi, err = m.machineFileApp.CreateFile(rc.MetaCtx, opForm.MachineFileOp)
	}
	attrs["machine"] = mi
	rc.ReqParam = attrs
	biz.ErrIsNil(err)
}

func (m *MachineFile) ReadFileContent(rc *req.Ctx) {
	opForm := rc.BindQuery[dto.MachineFileOp]()
	biz.ErrIsNil(m.authorizeFileOp(rc.MetaCtx, GetMachineCode(rc), opForm))
	readPath := opForm.Path
	ctx := rc.MetaCtx

	// 特殊处理rdp文件
	if opForm.Variant == entity.MachineVariantRdp {
		path := m.machineFileApp.GetRdpFilePath(rc.MetaCtx, rc.GetLoginAccount(), opForm.Path)
		fi, err := os.Stat(path)
		biz.ErrIsNil(err)
		biz.IsTrueI(ctx, fi.Size() < max_read_size, imsg.ErrFileTooLargeUseDownload)
		datas, err := os.ReadFile(path)
		biz.ErrIsNil(err)
		rc.ResData = string(datas)
		return
	}

	sftpFile, mi, err := m.machineFileApp.ReadFile(rc.MetaCtx, opForm)
	rc.ReqParam = collx.Kvs("machine", mi, "path", readPath)
	biz.ErrIsNil(err)
	defer sftpFile.Close()

	fileInfo, err := sftpFile.Stat()
	biz.ErrIsNilAppendErr(err, "stat file error: %s")
	filesize := fileInfo.Size()
	biz.IsTrueI(ctx, filesize < max_read_size, imsg.ErrFileTooLargeUseDownload)

	datas, err := io.ReadAll(sftpFile)
	biz.ErrIsNil(err)

	rc.ResData = string(datas)
}

func (m *MachineFile) DownloadFile(rc *req.Ctx) {
	opForm := rc.BindQuery[dto.MachineFileOp]()
	biz.ErrIsNil(m.authorizeFileOp(rc.MetaCtx, GetMachineCode(rc), opForm))

	readPath := opForm.Path

	// 截取文件名，如/usr/local/test.java -》 test.java
	path := strings.Split(readPath, "/")
	fileName := path[len(path)-1]

	if opForm.Variant == entity.MachineVariantRdp {
		path := m.machineFileApp.GetRdpFilePath(rc.MetaCtx, rc.GetLoginAccount(), opForm.Path)
		file, err := os.Open(path)
		biz.ErrIsNilAppendErr(err, "open file error: %s")
		defer file.Close()
		rc.Download(file, fileName)
		return
	}

	sftpFile, mi, err := m.machineFileApp.ReadFile(rc.MetaCtx, opForm)
	rc.ReqParam = collx.Kvs("machine", mi, "path", readPath)
	biz.ErrIsNilAppendErr(err, "open file error: %s")
	defer sftpFile.Close()

	rc.Download(sftpFile, fileName)
}

func (m *MachineFile) GetDirEntry(rc *req.Ctx) {
	opForm := rc.BindQuery[dto.MachineFileOp]()
	biz.ErrIsNil(m.authorizeFileOp(rc.MetaCtx, GetMachineCode(rc), opForm))
	readPath := opForm.Path
	rc.ReqParam = fmt.Sprintf("path: %s", readPath)

	fis, err := m.machineFileApp.ReadDir(rc.MetaCtx, opForm)
	biz.ErrIsNilAppendErr(err, "read dir error: %s")

	fisVO := make([]vo.MachineFileInfo, 0)
	for _, fi := range fis {
		name := fi.Name()
		if !strings.HasPrefix(name, "/") {
			name = "/" + name
		}
		path := name
		if readPath != "/" && readPath != "" {
			path = readPath + name
		}

		mfi := vo.MachineFileInfo{
			Name:    fi.Name(),
			Size:    fi.Size(),
			Path:    path,
			Type:    getFileType(fi.Mode()),
			Mode:    fi.Mode().String(),
			ModTime: timex.DefaultFormat(fi.ModTime()),
		}

		if sftpFs, ok := fi.Sys().(*sftp.FileStat); ok {
			mfi.UID = sftpFs.UID
			mfi.GID = sftpFs.GID
		}

		fisVO = append(fisVO, mfi)
	}
	sort.Sort(vo.MachineFileInfos(fisVO))
	rc.ResData = fisVO
}

func (m *MachineFile) GetDirSize(rc *req.Ctx) {
	opForm := rc.BindQuery[dto.MachineFileOp]()
	biz.ErrIsNil(m.authorizeFileOp(rc.MetaCtx, GetMachineCode(rc), opForm))

	size, err := m.machineFileApp.GetDirSize(rc.MetaCtx, opForm)
	biz.ErrIsNil(err)
	rc.ResData = size
}

func (m *MachineFile) GetFileStat(rc *req.Ctx) {
	opForm := rc.BindQuery[dto.MachineFileOp]()
	biz.ErrIsNil(m.authorizeFileOp(rc.MetaCtx, GetMachineCode(rc), opForm))
	res, err := m.machineFileApp.FileStat(rc.MetaCtx, opForm)
	biz.ErrIsNil(err, res)
	rc.ResData = res
}

func (m *MachineFile) WriteFileContent(rc *req.Ctx) {
	opForm := rc.BindJson[form.WriteFileContentForm]()
	biz.ErrIsNil(m.authorizeFileOp(rc.MetaCtx, GetMachineCode(rc), opForm.MachineFileOp))
	path := opForm.Path

	mi, err := m.machineFileApp.WriteFileContent(rc.MetaCtx, opForm.MachineFileOp, []byte(opForm.Content))
	rc.ReqParam = collx.Kvs("machine", mi, "path", path)
	biz.ErrIsNilAppendErr(err, "open file error: %s")
}

func (m *MachineFile) UploadFile(rc *req.Ctx) {
	// 从查询参数读取配置
	opForm := rc.BindQuery[dto.MachineFileOp]()
	biz.ErrIsNil(m.authorizeFileOp(rc.MetaCtx, GetMachineCode(rc), opForm))
	path := opForm.Path
	authCertCode := opForm.AuthCertCode
	uploadId := rc.Query("uploadId")                       // 前端传递的 uploadId
	isFolderUpload := rc.Query("isFolderUpload") == "true" // 是否是文件夹上传的一部分

	// 从查询参数获取文件名
	filename := rc.QueryDefault("filename", "upload_file")
	// 获取内容长度：-1 表示长度未知（chunked 请求），此时不能拿它做上限判断
	contentLength := rc.GetRequest().ContentLength
	knownContentLength := contentLength >= 0

	// MetaCtx 用于业务逻辑（如获取登录账号、 EventBus 等）
	metaCtx := rc.MetaCtx

	maxUploadFileSize := config.GetMachine(rc.MetaCtx).UploadMaxFileSize
	if knownContentLength {
		biz.IsTrueI(metaCtx, contentLength <= maxUploadFileSize, imsg.ErrUploadFileOutOfLimit, "size", maxUploadFileSize)
	}

	body := rc.GetRequest().Body
	defer body.Close()
	body = limitUploadBody(rc.GetWriter(), body, contentLength, maxUploadFileSize)

	// 是否需要推送进度通知
	hasProgressNotify := uploadId != ""

	// 进度通知消息模板
	progressMsgTmplChannel := msgdto.MsgTmplMachineFileUploadProgress
	if isFolderUpload {
		progressMsgTmplChannel = msgdto.MsgTmplMachineFolderUploadProgress
	}

	// 进度消息的公共字段（每次发布都拷贝成新 map 后再改）
	baseParams := collx.M{
		"authCertCode": authCertCode,
		"path":         path,
		"uploadId":     uploadId,
		"filename":     filename,
	}
	if knownContentLength {
		baseParams["totalSize"] = contentLength
	}
	receiverIds := []uint64{contextx.GetLoginAccount(metaCtx).Id}

	// publishProgress 每次都新建事件与参数副本（见 buildUploadProgressEvent 的说明）
	publishProgress := func(status string, uploadedSize int64) {
		global.EventBus.Publish(metaCtx, event.EventTopicMsgTmplSend, buildUploadProgressEvent(progressMsgTmplChannel, baseParams, receiverIds, status, uploadedSize))
	}

	var reader io.Reader = body
	if hasProgressNotify {
		reader = &progressReader{
			reader: body,
			onProgress: func(readSize int64) {
				publishProgress("uploading", readSize)
			},
		}
	}

	uploadedSize, mi, err := m.machineFileApp.UploadFile(metaCtx, opForm, filename, reader)
	rc.ReqParam = collx.Kvs("machine", mi, "path", fmt.Sprintf("%s/%s", path, filename))

	// 部分写入/应用层失败必须算失败（已知长度时比对实际写入字节数）
	err = resolveUploadOutcome(uploadedSize, contentLength, knownContentLength, err)

	if hasProgressNotify {
		// 终态必须带真实的已上传字节数，否则前端只能停在最后一次节流的进度上
		if err != nil {
			logx.WarnfContext(metaCtx, "[UploadFile] File upload incomplete: readSize=%d, total=%d, uploadId: %s", uploadedSize, contentLength, uploadId)
			publishProgress("error", uploadedSize)
		} else {
			publishProgress("complete", uploadedSize)
		}
	}

	// 发送文件上传结果消息
	// 文件夹上传时不发送单个文件的成功通知，只在全部完成后由前端发送一次
	if !isFolderUpload {
		msgEvent := &msgdto.MsgTmplSendEvent{
			TmplChannel: msgdto.MsgTmplMachineFileUploadSuccess,
			Params: collx.M{
				"filename": filename,
				"path":     path,
			},
			ReceiverIds: []uint64{contextx.GetLoginAccount(metaCtx).Id},
		}
		if err != nil {
			msgEvent.Params["error"] = err.Error()
			msgEvent.TmplChannel = msgdto.MsgTmplMachineFileUploadFail
		}
		if mi != nil {
			msgEvent.Params["machineName"] = mi.Name
			msgEvent.Params["machineCode"] = mi.Code
		}
		global.EventBus.Publish(metaCtx, event.EventTopicMsgTmplSend, msgEvent)
	}

	biz.ErrIsNilAppendErr(err, "upload file error: %s")
}

func (m *MachineFile) RemoveFile(rc *req.Ctx) {
	opForm := rc.BindJson[form.RemoveFileForm]()
	biz.ErrIsNil(m.authorizeFileOp(rc.MetaCtx, GetMachineCode(rc), opForm.MachineFileOp))

	mi, err := m.machineFileApp.RemoveFile(rc.MetaCtx, opForm.MachineFileOp, opForm.Paths...)
	rc.ReqParam = collx.Kvs("machine", mi, "path", opForm)
	biz.ErrIsNilAppendErr(err, "remove file error: %s")
}

func (m *MachineFile) CopyFile(rc *req.Ctx) {
	opForm := rc.BindJson[form.CopyFileForm]()
	biz.ErrIsNil(m.authorizeFileOp(rc.MetaCtx, GetMachineCode(rc), opForm.MachineFileOp))
	mi, err := m.machineFileApp.Copy(rc.MetaCtx, opForm.MachineFileOp, opForm.ToPath, opForm.Paths...)
	biz.ErrIsNilAppendErr(err, "file copy error: %s")
	rc.ReqParam = collx.Kvs("machine", mi, "cp", opForm)
}

func (m *MachineFile) MvFile(rc *req.Ctx) {
	opForm := rc.BindJson[form.CopyFileForm]()
	biz.ErrIsNil(m.authorizeFileOp(rc.MetaCtx, GetMachineCode(rc), opForm.MachineFileOp))
	mi, err := m.machineFileApp.Mv(rc.MetaCtx, opForm.MachineFileOp, opForm.ToPath, opForm.Paths...)
	rc.ReqParam = collx.Kvs("machine", mi, "mv", opForm)
	biz.ErrIsNilAppendErr(err, "file move error: %s")
}

func (m *MachineFile) Rename(rc *req.Ctx) {
	renameForm := rc.BindJson[form.RenameForm]()
	biz.ErrIsNil(m.authorizeFileOp(rc.MetaCtx, GetMachineCode(rc), renameForm.MachineFileOp))
	mi, err := m.machineFileApp.Rename(rc.MetaCtx, renameForm.MachineFileOp, renameForm.Newname)
	rc.ReqParam = collx.Kvs("machine", mi, "rename", renameForm)
	biz.ErrIsNilAppendErr(err, "file rename error: %s")
}

func getFileType(fm fs.FileMode) string {
	if fm.IsDir() {
		return dir
	}
	if fm.IsRegular() {
		return file
	}
	return dir
}

func GetMachineFileId(rc *req.Ctx) uint64 {
	fileId := cast.ToUint64(rc.PathParam("fileId"))
	biz.IsTrue(fileId != 0, "fileId error")
	return fileId
}
