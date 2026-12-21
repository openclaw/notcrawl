package store

import (
	"cmp"
	"slices"
	"strings"
)

func PreferredPageContentBlocks(blocks []Block, apiBlocksSynced bool) []Block {
	isRepair := func(block Block) bool { return block.Type == BlockTypeNotionMCPMarkdown }
	if !slices.ContainsFunc(blocks, isRepair) {
		return blocks
	}
	// Use the repair exclusively until the official block walk is complete.
	useRepair := !apiBlocksSynced
	var out []Block
	if apiBlocksSynced {
		out = make([]Block, 0, len(blocks))
	}
	for _, block := range blocks {
		if isRepair(block) == useRepair {
			out = append(out, block)
		}
	}
	return out
}

// BlockChildren gives search, Markdown and archive readers the same sibling order.
func BlockChildren(pageID string, blocks []Block) map[string][]Block {
	children := make(map[string][]Block)
	for _, block := range blocks {
		if block.ID != pageID {
			children[block.ParentID] = append(children[block.ParentID], block)
		}
	}
	for _, siblings := range children {
		slices.SortStableFunc(siblings, func(a, b Block) int {
			return cmp.Or(cmp.Compare(a.DisplayOrder, b.DisplayOrder),
				cmp.Compare(a.CreatedTime, b.CreatedTime), strings.Compare(a.ID, b.ID))
		})
	}
	return children
}
