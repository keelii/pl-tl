// Package content 加载 data/{locale}/ 下的 JSON 数据（方案 §5）。
// 每个 locale 维护完整数据；JSON 解码为 map[string]any/[]any，
// 不建立业务 Struct、不做业务字段校验。
package content

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// Store 保存一个 locale 的完整数据。
// key 为相对 data/{locale}/ 的路径（不带扩展名），如 "languages/index"。
type Store struct {
	Locale string
	data   map[string]any
}

// Load 读取 localeDir 下全部 .json 文件（递归）。
// JSON 语法错误立即返回；不检查业务字段。
func Load(localeDir string) (*Store, error) {
	s := &Store{Locale: filepath.Base(localeDir), data: map[string]any{}}
	err := filepath.WalkDir(localeDir, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() || !strings.HasSuffix(path, ".json") {
			return nil
		}
		rel, err := filepath.Rel(localeDir, path)
		if err != nil {
			return err
		}
		key := strings.TrimSuffix(filepath.ToSlash(rel), ".json")

		raw, err := os.ReadFile(path)
		if err != nil {
			return fmt.Errorf("read %s: %w", path, err)
		}
		var v any
		if err := json.Unmarshal(raw, &v); err != nil {
			return fmt.Errorf("parse %s: %w", path, err)
		}
		s.data[key] = v
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("load locale %s: %w", localeDir, err)
	}
	return s, nil
}

// Get 按路径 key 返回该 locale 的数据副本。
// 页面模板通过上下文访问数据，不直接调用本方法（由 generator 组装）。
func (s *Store) Get(key string) any {
	return s.data[key]
}

// Data 返回该 locale 的全部数据（以 key 为根字段的 map）。
// 供页面上下文组装使用；key 中的 "/" 转为嵌套 map 便于模板访问
// （如 "languages/index" → data.languages.index）。
func (s *Store) Data() map[string]any {
	root := map[string]any{}
	for key, v := range s.data {
		parts := strings.Split(key, "/")
		cur := root
		for i, p := range parts {
			if i == len(parts)-1 {
				cur[p] = v
				break
			}
			next, ok := cur[p].(map[string]any)
			if !ok {
				next = map[string]any{}
				cur[p] = next
			}
			cur = next
		}
	}
	return root
}

// Keys 返回全部数据 key（排序后），用于构建确定性输出与调试。
func (s *Store) Keys() []string {
	keys := make([]string, 0, len(s.data))
	for k := range s.data {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}
