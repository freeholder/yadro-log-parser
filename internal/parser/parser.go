package parser

import (
	"archive/tar"
	"archive/zip"
	"bufio"
	"compress/gzip"
	"context"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"yadro-log-parser/internal/domain"
)

type Parser struct {
	DataDir string
}

type sourceFile struct {
	Name string
	Data []byte
}

func New(dataDir string) Parser {
	return Parser{DataDir: dataDir}
}

func (p Parser) ParsePath(ctx context.Context, requestedPath string) (domain.ParsedLog, string, error) {
	fullPath, err := resolveDataPath(p.DataDir, requestedPath)
	if err != nil {
		return domain.ParsedLog{}, "", err
	}

	sources, err := readSources(ctx, fullPath)
	if err != nil {
		return domain.ParsedLog{}, fullPath, err
	}

	parsed, err := parseSources(sources)
	if err != nil {
		return domain.ParsedLog{}, fullPath, err
	}

	return parsed, fullPath, nil
}

func resolveDataPath(dataDir, requestedPath string) (string, error) {
	if strings.TrimSpace(requestedPath) == "" {
		return "", errors.New("path is required")
	}

	dataAbs, err := filepath.Abs(dataDir)
	if err != nil {
		return "", fmt.Errorf("resolve data dir: %w", err)
	}

	requested := filepath.Clean(filepath.FromSlash(strings.TrimSpace(requestedPath)))
	candidate := requested
	if !filepath.IsAbs(candidate) {
		firstPart := candidate
		if i := strings.IndexRune(candidate, filepath.Separator); i >= 0 {
			firstPart = candidate[:i]
		}
		if !strings.EqualFold(firstPart, filepath.Base(dataAbs)) {
			candidate = filepath.Join(dataAbs, candidate)
		}
	}

	candidateAbs, err := filepath.Abs(candidate)
	if err != nil {
		return "", fmt.Errorf("resolve log path: %w", err)
	}

	rel, err := filepath.Rel(dataAbs, candidateAbs)
	if err != nil {
		return "", fmt.Errorf("check data path: %w", err)
	}
	if rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || filepath.IsAbs(rel) {
		return "", fmt.Errorf("path must point inside %s", dataAbs)
	}

	return candidateAbs, nil
}

func readSources(ctx context.Context, path string) ([]sourceFile, error) {
	info, err := os.Stat(path)
	if err != nil {
		return nil, fmt.Errorf("open log path: %w", err)
	}
	if info.IsDir() {
		return readDirectory(ctx, path)
	}

	lower := strings.ToLower(path)
	switch {
	case strings.HasSuffix(lower, ".zip"):
		return readZip(path)
	case strings.HasSuffix(lower, ".tar.gz"), strings.HasSuffix(lower, ".tgz"):
		return readTarGZ(path)
	default:
		data, err := os.ReadFile(path)
		if err != nil {
			return nil, fmt.Errorf("read log file: %w", err)
		}
		return []sourceFile{{Name: filepath.Base(path), Data: data}}, nil
	}
}

func readDirectory(ctx context.Context, dir string) ([]sourceFile, error) {
	var sources []sourceFile
	err := filepath.WalkDir(dir, func(path string, entry os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		default:
		}
		if entry.IsDir() {
			return nil
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		name, err := filepath.Rel(dir, path)
		if err != nil {
			name = filepath.Base(path)
		}
		sources = append(sources, sourceFile{Name: name, Data: data})
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("read log directory: %w", err)
	}
	sort.Slice(sources, func(i, j int) bool { return sources[i].Name < sources[j].Name })
	return sources, nil
}

func readZip(path string) ([]sourceFile, error) {
	reader, err := zip.OpenReader(path)
	if err != nil {
		return nil, fmt.Errorf("open zip archive: %w", err)
	}
	defer reader.Close()

	var sources []sourceFile
	for _, file := range reader.File {
		if file.FileInfo().IsDir() {
			continue
		}
		rc, err := file.Open()
		if err != nil {
			return nil, fmt.Errorf("open archive file %s: %w", file.Name, err)
		}
		data, readErr := io.ReadAll(rc)
		closeErr := rc.Close()
		if readErr != nil {
			return nil, fmt.Errorf("read archive file %s: %w", file.Name, readErr)
		}
		if closeErr != nil {
			return nil, fmt.Errorf("close archive file %s: %w", file.Name, closeErr)
		}
		sources = append(sources, sourceFile{Name: file.Name, Data: data})
	}
	return sources, nil
}

func readTarGZ(path string) ([]sourceFile, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("open tar.gz archive: %w", err)
	}
	defer file.Close()

	gz, err := gzip.NewReader(file)
	if err != nil {
		return nil, fmt.Errorf("read gzip stream: %w", err)
	}
	defer gz.Close()

	tr := tar.NewReader(gz)
	var sources []sourceFile
	for {
		header, err := tr.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("read tar archive: %w", err)
		}
		if header.FileInfo().IsDir() {
			continue
		}
		data, err := io.ReadAll(tr)
		if err != nil {
			return nil, fmt.Errorf("read tar file %s: %w", header.Name, err)
		}
		sources = append(sources, sourceFile{Name: header.Name, Data: data})
	}
	return sources, nil
}

func parseSources(sources []sourceFile) (domain.ParsedLog, error) {
	if len(sources) == 0 {
		return domain.ParsedLog{}, errors.New("log archive is empty")
	}

	var result domain.ParsedLog
	infos := make(map[string]domain.NodeInfo)
	parsedKnownFile := false

	for _, source := range sources {
		text := string(source.Data)
		switch {
		case looksLikeDBCSV(text):
			parsedKnownFile = true
			part, err := parseDBCSV(source.Name, text)
			if err != nil {
				return domain.ParsedLog{}, err
			}
			result.Nodes = append(result.Nodes, part.Nodes...)
			result.Ports = append(result.Ports, part.Ports...)
			for _, info := range part.Infos {
				mergeInfo(infos, info)
			}
		case looksLikeSharpInfo(text):
			parsedKnownFile = true
			sharpInfos, err := parseSharpInfo(source.Name, text)
			if err != nil {
				return domain.ParsedLog{}, err
			}
			for _, info := range sharpInfos {
				mergeInfo(infos, info)
			}
		}
	}

	if !parsedKnownFile {
		return domain.ParsedLog{}, errors.New("no supported log files found")
	}
	for _, info := range infos {
		result.Infos = append(result.Infos, info)
	}

	if err := normalizeParsedLog(&result); err != nil {
		return domain.ParsedLog{}, err
	}
	return result, nil
}

func looksLikeDBCSV(text string) bool {
	return strings.Contains(text, "START_NODES") || strings.Contains(text, "START_PORTS")
}

func looksLikeSharpInfo(text string) bool {
	return strings.Contains(text, "SW_GUID=")
}

func parseDBCSV(name, text string) (domain.ParsedLog, error) {
	sections, err := parseSections(name, text)
	if err != nil {
		return domain.ParsedLog{}, err
	}
	if _, ok := sections["NODES"]; !ok {
		return domain.ParsedLog{}, fmt.Errorf("%s: START_NODES section is required", name)
	}
	if _, ok := sections["PORTS"]; !ok {
		return domain.ParsedLog{}, fmt.Errorf("%s: START_PORTS section is required", name)
	}

	nodes, err := parseNodes(sections["NODES"])
	if err != nil {
		return domain.ParsedLog{}, fmt.Errorf("%s: parse nodes: %w", name, err)
	}
	ports, err := parsePorts(sections["PORTS"])
	if err != nil {
		return domain.ParsedLog{}, fmt.Errorf("%s: parse ports: %w", name, err)
	}

	var infos []domain.NodeInfo
	if rows, ok := sections["SYSTEM_GENERAL_INFORMATION"]; ok {
		systemInfos, err := parseSystemInfo(rows)
		if err != nil {
			return domain.ParsedLog{}, fmt.Errorf("%s: parse system info: %w", name, err)
		}
		infos = append(infos, systemInfos...)
	}
	if rows, ok := sections["SWITCHES"]; ok {
		switchInfos, err := parseSwitchInfo(rows)
		if err != nil {
			return domain.ParsedLog{}, fmt.Errorf("%s: parse switches: %w", name, err)
		}
		infos = append(infos, switchInfos...)
	}

	return domain.ParsedLog{Nodes: nodes, Ports: ports, Infos: infos}, nil
}

func parseSections(name, text string) (map[string][]map[string]string, error) {
	scanner := bufio.NewScanner(strings.NewReader(text))
	scanner.Buffer(make([]byte, 64*1024), 16*1024*1024)

	sections := make(map[string][]map[string]string)
	var current string
	var lines []string
	lineNo := 0

	for scanner.Scan() {
		lineNo++
		line := strings.TrimRight(scanner.Text(), "\r")
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "START_") {
			if current != "" {
				return nil, fmt.Errorf("%s:%d: nested section %s", name, lineNo, trimmed)
			}
			current = strings.TrimPrefix(trimmed, "START_")
			lines = nil
			continue
		}
		if strings.HasPrefix(trimmed, "END_") {
			ended := strings.TrimPrefix(trimmed, "END_")
			if current == "" {
				return nil, fmt.Errorf("%s:%d: section end without start", name, lineNo)
			}
			if ended != current {
				return nil, fmt.Errorf("%s:%d: expected END_%s, got END_%s", name, lineNo, current, ended)
			}
			rows, err := parseCSVRows(current, lines)
			if err != nil {
				return nil, fmt.Errorf("%s:%d: %w", name, lineNo, err)
			}
			sections[current] = rows
			current = ""
			lines = nil
			continue
		}
		if current != "" && trimmed != "" {
			lines = append(lines, line)
		}
	}
	if err := scanner.Err(); err != nil {
		return nil, fmt.Errorf("%s: scan file: %w", name, err)
	}
	if current != "" {
		return nil, fmt.Errorf("%s: section START_%s is not closed", name, current)
	}
	return sections, nil
}

func parseCSVRows(section string, lines []string) ([]map[string]string, error) {
	if len(lines) == 0 {
		return nil, fmt.Errorf("%s section has no header", section)
	}
	reader := csv.NewReader(strings.NewReader(strings.Join(lines, "\n")))
	reader.FieldsPerRecord = -1
	records, err := reader.ReadAll()
	if err != nil {
		return nil, fmt.Errorf("%s section is not valid CSV: %w", section, err)
	}
	if len(records) == 0 {
		return nil, fmt.Errorf("%s section has no header", section)
	}
	headers := records[0]
	for i := range headers {
		headers[i] = strings.TrimSpace(headers[i])
		if headers[i] == "" {
			return nil, fmt.Errorf("%s section has empty header at column %d", section, i+1)
		}
	}

	rows := make([]map[string]string, 0, len(records)-1)
	for rowIndex, record := range records[1:] {
		if len(record) != len(headers) {
			return nil, fmt.Errorf("%s row %d has %d fields, want %d", section, rowIndex+2, len(record), len(headers))
		}
		row := make(map[string]string, len(headers))
		for i, header := range headers {
			row[header] = strings.TrimSpace(record[i])
		}
		rows = append(rows, row)
	}
	return rows, nil
}

func parseNodes(rows []map[string]string) ([]domain.Node, error) {
	nodes := make([]domain.Node, 0, len(rows))
	seen := make(map[string]struct{})
	for i, row := range rows {
		nodeGUID := row["NodeGUID"]
		if nodeGUID == "" {
			return nil, fmt.Errorf("row %d: NodeGUID is required", i+1)
		}
		key := normalizeGUID(nodeGUID)
		if _, ok := seen[key]; ok {
			return nil, fmt.Errorf("row %d: duplicated NodeGUID %s", i+1, nodeGUID)
		}
		seen[key] = struct{}{}

		numPorts, err := atoiOptional(row["NumPorts"])
		if err != nil {
			return nil, fmt.Errorf("row %d: invalid NumPorts: %w", i+1, err)
		}

		nodes = append(nodes, domain.Node{
			ExternalID:      nodeGUID,
			Name:            firstNonEmpty(row["NodeDesc"], nodeGUID),
			Type:            nodeType(row["NodeType"]),
			NumPorts:        numPorts,
			SystemImageGUID: row["SystemImageGUID"],
			NodeGUID:        nodeGUID,
			PortGUID:        row["PortGUID"],
			Raw:             copyMap(row),
		})
	}
	return nodes, nil
}

func parsePorts(rows []map[string]string) ([]domain.Port, error) {
	ports := make([]domain.Port, 0, len(rows))
	seen := make(map[string]struct{})
	for i, row := range rows {
		nodeGUID := row["NodeGuid"]
		if nodeGUID == "" {
			nodeGUID = row["NodeGUID"]
		}
		if nodeGUID == "" {
			return nil, fmt.Errorf("row %d: NodeGuid is required", i+1)
		}
		portNum, err := atoiRequired(row["PortNum"])
		if err != nil {
			return nil, fmt.Errorf("row %d: invalid PortNum: %w", i+1, err)
		}
		key := normalizeGUID(nodeGUID) + ":" + strconv.Itoa(portNum)
		if _, ok := seen[key]; ok {
			return nil, fmt.Errorf("row %d: duplicated port %s", i+1, key)
		}
		seen[key] = struct{}{}

		externalID := nodeGUID + ":" + strconv.Itoa(portNum)
		ports = append(ports, domain.Port{
			ExternalID:    externalID,
			NodeGUID:      nodeGUID,
			PortGUID:      row["PortGuid"],
			PortNum:       portNum,
			Name:          "port-" + strconv.Itoa(portNum),
			LID:           row["LID"],
			State:         row["PortState"],
			PhysicalState: row["PortPhyState"],
			SpeedActive:   row["LinkSpeedActv"],
			WidthActive:   row["LinkWidthActv"],
			Raw:           copyMap(row),
		})
	}
	return ports, nil
}

func parseSystemInfo(rows []map[string]string) ([]domain.NodeInfo, error) {
	infos := make([]domain.NodeInfo, 0, len(rows))
	for i, row := range rows {
		nodeGUID := row["NodeGuid"]
		if nodeGUID == "" {
			nodeGUID = row["NodeGUID"]
		}
		if nodeGUID == "" {
			return nil, fmt.Errorf("row %d: NodeGuid is required", i+1)
		}
		infos = append(infos, domain.NodeInfo{
			NodeGUID:     nodeGUID,
			SerialNumber: row["SerialNumber"],
			PartNumber:   row["PartNumber"],
			Revision:     row["Revision"],
			ProductName:  row["ProductName"],
			Raw:          copyMap(row),
		})
	}
	return infos, nil
}

func parseSwitchInfo(rows []map[string]string) ([]domain.NodeInfo, error) {
	infos := make([]domain.NodeInfo, 0, len(rows))
	for i, row := range rows {
		nodeGUID := row["NodeGUID"]
		if nodeGUID == "" {
			return nil, fmt.Errorf("row %d: NodeGUID is required", i+1)
		}
		infos = append(infos, domain.NodeInfo{
			NodeGUID:   nodeGUID,
			SwitchInfo: copyMap(row),
		})
	}
	return infos, nil
}

func parseSharpInfo(name, text string) ([]domain.NodeInfo, error) {
	scanner := bufio.NewScanner(strings.NewReader(text))
	scanner.Buffer(make([]byte, 64*1024), 4*1024*1024)

	var infos []domain.NodeInfo
	var currentGUID string
	current := make(map[string]string)
	lineNo := 0

	flush := func() {
		if currentGUID == "" {
			return
		}
		infos = append(infos, domain.NodeInfo{
			NodeGUID:  canonicalGUID(currentGUID),
			SharpInfo: copyMap(current),
		})
		currentGUID = ""
		current = make(map[string]string)
	}

	for scanner.Scan() {
		lineNo++
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "---") {
			continue
		}
		if strings.HasPrefix(line, "SW_GUID=") {
			flush()
			currentGUID = strings.TrimSpace(strings.TrimPrefix(line, "SW_GUID="))
			if currentGUID == "" {
				return nil, fmt.Errorf("%s:%d: empty SW_GUID", name, lineNo)
			}
			continue
		}
		if currentGUID == "" {
			return nil, fmt.Errorf("%s:%d: parameter before SW_GUID", name, lineNo)
		}
		parts := strings.SplitN(line, "=", 2)
		if len(parts) != 2 {
			return nil, fmt.Errorf("%s:%d: expected key = value", name, lineNo)
		}
		key := strings.TrimSpace(parts[0])
		value := strings.TrimSpace(parts[1])
		if key == "" {
			return nil, fmt.Errorf("%s:%d: empty key", name, lineNo)
		}
		current[key] = value
	}
	if err := scanner.Err(); err != nil {
		return nil, fmt.Errorf("%s: scan sharp info: %w", name, err)
	}
	flush()
	return infos, nil
}

func normalizeParsedLog(parsed *domain.ParsedLog) error {
	nodesByGUID := make(map[string]int)
	for i := range parsed.Nodes {
		key := normalizeGUID(parsed.Nodes[i].NodeGUID)
		nodesByGUID[key] = i
	}

	for _, port := range parsed.Ports {
		key := normalizeGUID(port.NodeGUID)
		if _, ok := nodesByGUID[key]; ok {
			continue
		}
		node := domain.Node{
			ExternalID: port.NodeGUID,
			Name:       port.NodeGUID,
			Type:       "unknown",
			NodeGUID:   port.NodeGUID,
			Raw:        map[string]string{"NodeGUID": port.NodeGUID, "source": "port_reference"},
		}
		parsed.Nodes = append(parsed.Nodes, node)
		nodesByGUID[key] = len(parsed.Nodes) - 1
	}

	for _, info := range parsed.Infos {
		if info.NodeGUID == "" {
			continue
		}
		key := normalizeGUID(info.NodeGUID)
		if _, ok := nodesByGUID[key]; ok {
			continue
		}
		node := domain.Node{
			ExternalID: info.NodeGUID,
			Name:       info.NodeGUID,
			Type:       "unknown",
			NodeGUID:   info.NodeGUID,
			Raw:        map[string]string{"NodeGUID": info.NodeGUID, "source": "info_reference"},
		}
		parsed.Nodes = append(parsed.Nodes, node)
		nodesByGUID[key] = len(parsed.Nodes) - 1
	}

	if len(parsed.Nodes) == 0 {
		return errors.New("parsed log has no nodes")
	}
	if len(parsed.Ports) == 0 {
		return errors.New("parsed log has no ports")
	}
	return nil
}

func mergeInfo(infos map[string]domain.NodeInfo, next domain.NodeInfo) {
	if next.NodeGUID == "" {
		return
	}
	key := normalizeGUID(next.NodeGUID)
	current := infos[key]
	if current.NodeGUID == "" {
		current.NodeGUID = next.NodeGUID
	}
	if next.SerialNumber != "" {
		current.SerialNumber = next.SerialNumber
	}
	if next.PartNumber != "" {
		current.PartNumber = next.PartNumber
	}
	if next.Revision != "" {
		current.Revision = next.Revision
	}
	if next.ProductName != "" {
		current.ProductName = next.ProductName
	}
	current.Raw = mergeMaps(current.Raw, next.Raw)
	current.SharpInfo = mergeMaps(current.SharpInfo, next.SharpInfo)
	current.SwitchInfo = mergeMaps(current.SwitchInfo, next.SwitchInfo)
	infos[key] = current
}

func mergeMaps(a, b map[string]string) map[string]string {
	if len(a) == 0 && len(b) == 0 {
		return nil
	}
	result := make(map[string]string, len(a)+len(b))
	for k, v := range a {
		result[k] = v
	}
	for k, v := range b {
		result[k] = v
	}
	return result
}

func copyMap(in map[string]string) map[string]string {
	if len(in) == 0 {
		return nil
	}
	out := make(map[string]string, len(in))
	for k, v := range in {
		out[k] = v
	}
	return out
}

func nodeType(value string) string {
	switch strings.TrimSpace(value) {
	case "1":
		return "host"
	case "2":
		return "switch"
	default:
		return "unknown"
	}
}

func atoiRequired(value string) (int, error) {
	if strings.TrimSpace(value) == "" {
		return 0, errors.New("value is required")
	}
	return strconv.Atoi(value)
}

func atoiOptional(value string) (int, error) {
	if strings.TrimSpace(value) == "" || strings.EqualFold(value, "N/A") {
		return 0, nil
	}
	return strconv.Atoi(value)
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return value
		}
	}
	return ""
}

func canonicalGUID(value string) string {
	value = strings.TrimSpace(value)
	if value == "" || strings.HasPrefix(strings.ToLower(value), "0x") {
		return value
	}
	return "0x" + value
}

func normalizeGUID(value string) string {
	value = strings.ToLower(strings.TrimSpace(value))
	value = strings.TrimPrefix(value, "0x")
	return value
}
