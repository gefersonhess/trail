package server

import (
	"errors"
	"fmt"

	"github.com/gefersonhess/trail/internal/core"
	"github.com/gefersonhess/trail/internal/protocol"
)

var errUnknownStatus = errors.New("file has no status")

func toFile(file core.File, lang language) (protocol.File, error) {
	status, err := fileStatus(file.Status)
	if err != nil {
		return protocol.File{}, fmt.Errorf("converting status: %w", err)
	}
	converted := protocol.File{
		Path:   file.Path,
		Status: status,
		Binary: file.Binary,
		Hunks:  []string{},
	}
	if file.OldPath != file.Path {
		converted.OldPath = file.OldPath
	}
	if lang != nil {
		converted.Language = lang.ID()
		converted.Test = lang.IsTest(file.Path)
	}
	for _, h := range file.Hunks {
		converted.Hunks = append(converted.Hunks, string(h.ID))
	}
	return converted, nil
}

func fileStatus(s core.FileStatus) (protocol.FileStatus, error) {
	switch s {
	case core.FileAdded:
		return protocol.FileAdded, nil
	case core.FileModified:
		return protocol.FileModified, nil
	case core.FileDeleted:
		return protocol.FileDeleted, nil
	case core.FileRenamed:
		return protocol.FileRenamed, nil
	case core.FileCopied:
		return protocol.FileCopied, nil
	case core.FileStatusUnknown:
	}
	return "", errUnknownStatus
}

func toHunks(file core.File) []protocol.Hunk {
	hunks := make([]protocol.Hunk, 0, len(file.Hunks))
	for _, h := range file.Hunks {
		hunks = append(hunks, protocol.Hunk{
			ID:   string(h.ID),
			Path: file.Path,
			Old:  protocol.Span{Start: int(h.Old.Start), Count: h.Old.Count},
			New:  protocol.Span{Start: int(h.New.Start), Count: h.New.Count},
		})
	}
	return hunks
}

func toNodes(nodes []core.Node) []protocol.Node {
	converted := make([]protocol.Node, 0, len(nodes))
	for _, n := range nodes {
		status, ok := nodeStatus(n.Status)
		if !ok {
			continue
		}
		converted = append(converted, protocol.Node{
			ID:        string(n.ID),
			Short:     n.Short,
			Package:   n.Package,
			Condition: n.Condition,
			Kind:      nodeKind(n.Kind),
			Status:    status,
			Path:      n.Path,
			Lines:     [2]int{int(n.Start), int(n.End)},
			Hunks:     hunkIDs(n.Hunks),
			Test:      n.Test,
		})
		if n.BaseStart != 0 {
			converted[len(converted)-1].BaseLines = &[2]int{int(n.BaseStart), int(n.BaseEnd)}
		}
	}
	return converted
}

func nodeStatus(s core.NodeStatus) (protocol.NodeStatus, bool) {
	switch s {
	case core.NodeAdded:
		return protocol.NodeAdded, true
	case core.NodeChanged:
		return protocol.NodeChanged, true
	case core.NodeDeleted:
		return protocol.NodeDeleted, true
	case core.NodeContext:
		return protocol.NodeContext, true
	case core.NodeStatusUnknown:
	}
	return "", false
}

func nodeKind(k core.Kind) protocol.NodeKind {
	switch k {
	case core.KindFunction:
		return protocol.NodeFunction
	case core.KindMethod:
		return protocol.NodeMethod
	case core.KindType:
		return protocol.NodeType
	case core.KindConst:
		return protocol.NodeConst
	case core.KindVar:
		return protocol.NodeVar
	case core.KindUnknown:
	}
	return ""
}

func hunkIDs(hunks []core.HunkID) []string {
	ids := make([]string, len(hunks))
	for i, h := range hunks {
		ids[i] = string(h)
	}
	return ids
}
