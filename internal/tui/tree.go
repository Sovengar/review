package tui

import (
	"sort"
	"strings"

	"reviewcli.dev/review/internal/wire"
)

type treeRow struct {
	label      string
	path       string
	depth      int
	dir        bool
	entryIndex int
	kind       string
}

type treeNode struct {
	name       string
	path       string
	dir        bool
	entryIndex int
	kind       string
	children   []*treeNode
}

func buildTree(entries []wire.TreeEntry) *treeNode {
	root := &treeNode{dir: true}
	for i, e := range entries {
		parts := strings.Split(strings.Trim(e.Path, "/"), "/")
		cur := root
		for j, part := range parts {
			last := j == len(parts)-1
			var child *treeNode
			for _, c := range cur.children {
				if c.name == part && c.dir == !last {
					child = c
					break
				}
			}
			if child == nil {
				child = &treeNode{name: part, dir: !last, entryIndex: -1}
				child.path = strings.Join(parts[:j+1], "/")
				cur.children = append(cur.children, child)
			}
			cur = child
			if last {
				cur.entryIndex = i
				cur.kind = e.Kind
			}
		}
	}
	sortTree(root)
	return root
}

func sortTree(n *treeNode) {
	sort.SliceStable(n.children, func(i, j int) bool {
		a, b := n.children[i], n.children[j]
		if a.dir != b.dir {
			return a.dir
		}
		return a.name < b.name
	})
	for _, c := range n.children {
		sortTree(c)
	}
}

func flattenTree(root *treeNode) []treeRow {
	var rows []treeRow
	var walk func(n *treeNode, depth int)
	walk = func(n *treeNode, depth int) {
		for _, c := range n.children {
			if c.dir {
				// A directory that only leads to another directory shows as one
				// row ("internal/ui/"), not as a chain of single-child rows.
				label, dir := c.name+"/", c
				for len(dir.children) == 1 && dir.children[0].dir {
					dir = dir.children[0]
					label += dir.name + "/"
				}
				rows = append(rows, treeRow{label: label, path: dir.path, depth: depth, dir: true, entryIndex: -1})
				walk(dir, depth+1)
				continue
			}
			// The tree already shows the directory chain in its own rows, so a
			// file row shows only the base name; path keeps the full identity.
			rows = append(rows, treeRow{label: c.name, path: c.path, depth: depth, entryIndex: c.entryIndex, kind: c.kind})
		}
	}
	walk(root, 0)
	return rows
}

// changedTreeEntries narrows the tree to files that actually changed in the
// view. Directories survive only when a changed file lives under them.
func changedTreeEntries(files []wire.FileDiff) []wire.TreeEntry {
	entries := make([]wire.TreeEntry, 0, len(files))
	for _, f := range files {
		kind := "file"
		if f.TooLarge {
			kind = "tooLarge"
		} else if f.Binary {
			kind = "binary"
		}
		entries = append(entries, wire.TreeEntry{Path: f.Path, Kind: kind})
	}
	return entries
}

func treeDisplay(s State) ([]treeRow, int) {
	entries := changedTreeEntries(s.View.Files)
	rows := flattenTree(buildTree(entries))
	selected := -1
	for i, r := range rows {
		if !r.dir && r.entryIndex == s.FileCursor {
			selected = i
			break
		}
	}
	return rows, selected
}

// fileRowOrder lists the explorer file rows in display order as indexes into
// View.Files. Arrow keys follow the tree, not the git path order, so a file
// rendered at the bottom is reachable by moving down.
func fileRowOrder(s State) []int {
	rows, _ := treeDisplay(s)
	order := make([]int, 0, len(rows))
	for _, r := range rows {
		if !r.dir {
			order = append(order, r.entryIndex)
		}
	}
	return order
}

// rowPos returns the position of cursor inside order, or -1.
func rowPos(order []int, cursor int) int {
	for i, idx := range order {
		if idx == cursor {
			return i
		}
	}
	return -1
}
