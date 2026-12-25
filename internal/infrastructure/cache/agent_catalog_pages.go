package cache

import (
	"slices"
	"strconv"

	"github.com/bytedance/sonic"
	wire "github.com/hcd233/aris-mass/internal/common/agentwire"
	"github.com/hcd233/aris-mass/internal/common/constant"
	"github.com/hcd233/aris-mass/internal/common/ierr"
)

// 页体存储空 catalogId，读出时填充当前 UUID。仅在真实溢出时移动会话，重新核算变动后的页数位宽。
func indexCatalogPages(pages []wire.CatalogPage, h *wire.Harness, index map[string]string) error {
	for {
		sizes := make([]int, len(pages))
		var total int
		for i := range pages {
			pages[i].Parts = len(pages)
			body, err := sonic.MarshalString(pages[i])
			if err != nil {
				return ierr.ErrInternal
			}
			sizes[i] = len(body) + len(h.CatalogID)
			total += sizes[i]
			index["page:"+strconv.Itoa(i)] = body
		}
		if slices.Max(sizes) <= constant.AgentMaxPageBytes {
			if total > constant.AgentMaxCatalogBytes {
				return ierr.ErrBadRequest
			}
			h.Parts = len(pages)
			index["bytes"] = strconv.Itoa(total)
			break
		}
		var err error
		pages, err = moveOverflow(pages, sizes, len(h.CatalogID))
		if err != nil {
			return err
		}
	}
	for i, page := range pages {
		for _, item := range page.Sessions {
			index["part:"+item.SessionID] = strconv.Itoa(i)
		}
	}
	return nil
}

// 数组已有元素时才需要一个分隔逗号。
func sessionBytes(size, existing int) int {
	if existing > 0 {
		return size + 1
	}
	return size
}

func moveOverflow(pages []wire.CatalogPage, sizes []int, idBytes int) ([]wire.CatalogPage, error) {
	for i := range pages {
		for sizes[i] > constant.AgentMaxPageBytes {
			rows := pages[i].Sessions
			if len(rows) == 0 {
				return nil, ierr.ErrBadRequest
			}
			last := len(rows) - 1
			row := rows[last]
			body, err := sonic.Marshal(row)
			if err != nil {
				return nil, ierr.ErrInternal
			}
			dst := 0
			for dst < len(pages) && sizes[dst]+sessionBytes(len(body), len(pages[dst].Sessions)) > constant.AgentMaxPageBytes {
				dst++
			}
			if dst == len(pages) {
				page := wire.CatalogPage{
					Part: dst, Parts: dst + 1, ModelSelection: pages[i].ModelSelection,
					Workspaces: []wire.Workspace{}, Sessions: []wire.Session{},
				}
				header, err := sonic.Marshal(page)
				if err != nil || dst >= constant.AgentMaxParts || len(header)+idBytes+len(body) > constant.AgentMaxPageBytes {
					return nil, ierr.ErrBadRequest
				}
				pages = append(pages, page)
				sizes = append(sizes, len(header)+idBytes)
			}
			sizes[i] -= sessionBytes(len(body), last)
			pages[i].Sessions = rows[:last]
			sizes[dst] += sessionBytes(len(body), len(pages[dst].Sessions))
			pages[dst].Sessions = append(pages[dst].Sessions, row)
		}
	}
	return pages, nil
}
