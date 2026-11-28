package ymlx

import (
	"bytes"
	"errors"
	"io"
	"os"

	"gopkg.in/yaml.v3"
)

// 从指定路径加载yaml文件
func LoadYml(path string, out any) error {
	yamlFileBytes, readErr := os.ReadFile(path)
	if readErr != nil {
		return readErr
	}
	// yaml解析
	err := yaml.Unmarshal(yamlFileBytes, out)
	if err != nil {
		return errors.New("无法解析 [" + path + "] -- " + err.Error())
	}
	return nil
}

func LoadYmlByString(yamlStr string, out any) error {
	// yaml解析
	return yaml.Unmarshal([]byte(yamlStr), out)
}

// LoadYmlStrict 从指定路径严格加载yaml文件：未知字段（如笔误的键名 context_path）报错而非静默忽略。
// 配置文件加载必须用本函数——非严格模式下笔误键被吞掉，应用会以错误配置静默启动。
// 与 LoadYml 一致：文件不存在返回原始 os 错误（调用方可 errors.Is(err, os.ErrNotExist) 分类）；
// 空文件视为合法（全部走默认值），不报 EOF。
func LoadYmlStrict(path string, out any) error {
	yamlFileBytes, readErr := os.ReadFile(path)
	if readErr != nil {
		return readErr
	}
	dec := yaml.NewDecoder(bytes.NewReader(yamlFileBytes))
	dec.KnownFields(true)
	if err := dec.Decode(out); err != nil {
		if errors.Is(err, io.EOF) {
			return nil
		}
		return errors.New("无法解析 [" + path + "] -- " + err.Error())
	}
	return nil
}
