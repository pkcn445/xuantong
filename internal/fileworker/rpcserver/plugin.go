package rpcserver

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"strings"

	"xuantong/internal/fileworker/meta"
	"xuantong/internal/fileworker/storage"
	"xuantong/sdk/pluginsdk"
	pb "xuantong/sdk/proto"
	"xuantong/sdk/util"
)

// protectedTrojanNames 是不允许删除的产物（后门源码包，供目标机现场编译）。
var protectedTrojanNames = map[string]bool{
	"linux后门源码.tar":   true,
	"windows后门源码.tar": true,
}

// isProtectedTrojan 供删除接口判断产物是否受保护。
func isProtectedTrojan(name string) bool {
	return protectedTrojanNames[strings.TrimSpace(name)]
}

// ProcessPlugin 加工 temp 桶里的插件包 zip（旧操作员接口 /c2/plugininfo 的 RPC 化）。
//
// 流程：解 zip 到临时目录 -> 读 config.json -> 把插件二进制（普通插件 main/main.exe，
// BOF 插件 main.o/main.obj/main 或 binary 指定）存进 plugin 分区 -> 写 plugin 表 ->
// 清理临时对象。BOF 插件会校验 COFF Machine 并持久化规范化 manifest。
//
// 包格式的解析、载荷定位与校验都走插件 SDK 的共享实现，节点侧不另存一份。
func (s *Server) ProcessPlugin(ctx context.Context, req *pb.ProcessPluginReq) (*pb.Ack, error) {
	if !storage.ValidKey(req.ObjectKey) {
		return &pb.Ack{Ok: false, Message: "非法的对象 key"}, nil
	}

	tmpDir, err := os.MkdirTemp("", "xt-plugin-")
	if err != nil {
		return &pb.Ack{Ok: false, Message: "创建临时目录失败"}, nil
	}
	defer os.RemoveAll(tmpDir)

	zipPath := filepath.Join(tmpDir, "plugin.zip")
	if err := s.saveToFile(storage.BucketTemp, req.ObjectKey, zipPath); err != nil {
		return &pb.Ack{Ok: false, Message: "读取插件包失败"}, nil
	}
	extractDir := filepath.Join(tmpDir, "src")
	if err := util.Unzip(zipPath, extractDir); err != nil {
		return &pb.Ack{Ok: false, Message: "解压文件失败"}, nil
	}

	raw, err := os.ReadFile(filepath.Join(extractDir, pluginsdk.ConfigFileName))
	if err != nil {
		return &pb.Ack{Ok: false, Message: "读取插件配置文件失败"}, nil
	}
	if len(raw) > 64<<10 {
		return &pb.Ack{Ok: false, Message: "插件配置文件过大"}, nil
	}
	cfg, err := pluginsdk.ParseConfig(raw)
	if err != nil {
		return &pb.Ack{Ok: false, Message: "格式化失败"}, nil
	}

	var (
		binary       string
		manifestJSON string
	)
	if cfg.Kind() == pluginsdk.KindBOF {
		if !strings.EqualFold(cfg.Executor, pluginsdk.FileTypeBOF) {
			return &pb.Ack{Ok: false, Message: "BOF 插件的 executor 必须为 bof"}, nil
		}
		m, err := cfg.Manifest()
		if err != nil {
			return &pb.Ack{Ok: false, Message: "BOF manifest 非法：" + err.Error()}, nil
		}
		mb, err := m.Marshal()
		if err != nil {
			return &pb.Ack{Ok: false, Message: "BOF manifest 序列化失败"}, nil
		}
		manifestJSON = string(mb)

		binary, err = pluginsdk.FindPayload(extractDir, cfg)
		if err != nil {
			return &pb.Ack{Ok: false, Message: "BOF 插件包缺少 main.o/main.obj/main"}, nil
		}
		data, err := os.ReadFile(binary)
		if err != nil {
			return &pb.Ack{Ok: false, Message: "读取 BOF 对象失败"}, nil
		}
		if err := pluginsdk.ValidatePayload(cfg, data); err != nil {
			return &pb.Ack{Ok: false, Message: "BOF 对象校验失败：" + err.Error()}, nil
		}
		cfg.Filetype = pluginsdk.FileTypeBOF
		cfg.Executor = pluginsdk.FileTypeBOF
	} else if cfg.Kind() == pluginsdk.KindPE {
		if !strings.EqualFold(cfg.Executor, pluginsdk.FileTypePE) {
			return &pb.Ack{Ok: false, Message: "PE 插件的 executor 必须为 pe"}, nil
		}
		m, err := cfg.Manifest()
		if err != nil {
			return &pb.Ack{Ok: false, Message: "PE manifest 非法：" + err.Error()}, nil
		}
		mb, err := m.Marshal()
		if err != nil {
			return &pb.Ack{Ok: false, Message: "PE manifest 序列化失败"}, nil
		}
		manifestJSON = string(mb)

		binary, err = pluginsdk.FindPayload(extractDir, cfg)
		if err != nil {
			return &pb.Ack{Ok: false, Message: "PE 插件包缺少 main.dll/main.exe"}, nil
		}
		data, err := os.ReadFile(binary)
		if err != nil {
			return &pb.Ack{Ok: false, Message: "读取 PE 映像失败"}, nil
		}
		if err := pluginsdk.ValidatePayload(cfg, data); err != nil {
			return &pb.Ack{Ok: false, Message: "PE 映像校验失败：" + err.Error()}, nil
		}
		cfg.Filetype = pluginsdk.FileTypePE
		cfg.Executor = pluginsdk.FileTypePE
	} else {
		binary, err = pluginsdk.FindPayload(extractDir, cfg)
		if err != nil {
			return &pb.Ack{Ok: false, Message: "插件包内缺少 main/main.exe"}, nil
		}
		if cfg.Kind() == pluginsdk.KindELF {
			data, err := os.ReadFile(binary)
			if err != nil {
				return &pb.Ack{Ok: false, Message: "读取插件二进制失败"}, nil
			}
			if err := pluginsdk.ValidatePayload(cfg, data); err != nil {
				return &pb.Ack{Ok: false, Message: "ELF 插件校验失败：" + err.Error()}, nil
			}
		}
	}

	pluginID := util.CreateUUID()
	if err := s.saveFromFile(storage.BucketPlugin, pluginID, binary); err != nil {
		return &pb.Ack{Ok: false, Message: "保存插件失败"}, nil
	}
	if err := meta.AddPlugin(cfg.Pluginname, filepath.Base(binary), cfg.Filetype,
		cfg.Executor, cfg.Version, cfg.Author, cfg.Descript, cfg.CategoryID(), cfg.Arch,
		manifestJSON, pluginID); err != nil {
		_ = s.Storage.Delete(storage.BucketPlugin, pluginID)
		return &pb.Ack{Ok: false, Message: "创建数据记录错误"}, nil
	}
	// 插件包本身不再需要
	_ = s.Storage.Delete(storage.BucketTemp, req.ObjectKey)
	return &pb.Ack{Ok: true, Message: "添加插件成功"}, nil
}

// saveToFile 把存储对象落地到本地文件（解包等需要真实路径的场景）。
func (s *Server) saveToFile(bucket, key, dst string) error {
	r, err := s.Storage.NewReader(bucket, key)
	if err != nil {
		return err
	}
	defer r.Close()
	f, err := os.Create(dst)
	if err != nil {
		return err
	}
	defer f.Close()
	_, err = io.Copy(f, r)
	return err
}

// saveFromFile 把本地文件写进存储。
func (s *Server) saveFromFile(bucket, key, src string) error {
	f, err := os.Open(src)
	if err != nil {
		return err
	}
	defer f.Close()
	w, err := s.Storage.NewWriter(bucket, key)
	if err != nil {
		return err
	}
	defer w.Close()
	buf := make([]byte, 1024*1024)
	var off int64
	for {
		n, rerr := f.Read(buf)
		if n > 0 {
			if _, werr := w.WriteAt(buf[:n], off); werr != nil {
				return werr
			}
			off += int64(n)
		}
		if rerr != nil {
			return nil
		}
	}
}
