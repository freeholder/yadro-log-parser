package storage

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"yadro-log-parser/internal/domain"
)

var ErrNotFound = errors.New("not found")

type Store struct {
	db *sql.DB
}

func New(db *sql.DB) Store {
	return Store{db: db}
}

func (s Store) SaveParsedLog(ctx context.Context, path string, parsed domain.ParsedLog, duration time.Duration) (int64, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, fmt.Errorf("start transaction: %w", err)
	}
	defer tx.Rollback()

	var logID int64
	err = tx.QueryRowContext(ctx, `
		INSERT INTO logs(file_path, status, nodes_count, ports_count, parsed_at, parse_duration_ms)
		VALUES ($1, 'parsed', $2, $3, now(), $4)
		RETURNING id
	`, path, len(parsed.Nodes), len(parsed.Ports), duration.Milliseconds()).Scan(&logID)
	if err != nil {
		return 0, fmt.Errorf("insert log: %w", err)
	}

	nodeIDs := make(map[string]int64, len(parsed.Nodes))
	for _, node := range parsed.Nodes {
		raw, err := jsonMap(node.Raw)
		if err != nil {
			return 0, fmt.Errorf("encode node %s: %w", node.NodeGUID, err)
		}
		var nodeID int64
		err = tx.QueryRowContext(ctx, `
			INSERT INTO nodes(log_id, external_id, name, type, num_ports, system_image_guid, node_guid, port_guid, raw)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)
			RETURNING id
		`, logID, node.ExternalID, node.Name, node.Type, node.NumPorts, node.SystemImageGUID, node.NodeGUID, node.PortGUID, raw).Scan(&nodeID)
		if err != nil {
			return 0, fmt.Errorf("insert node %s: %w", node.NodeGUID, err)
		}
		nodeIDs[normalizeGUID(node.NodeGUID)] = nodeID
	}

	for _, info := range parsed.Infos {
		nodeID, ok := nodeIDs[normalizeGUID(info.NodeGUID)]
		if !ok {
			continue
		}
		raw, err := jsonMap(info.Raw)
		if err != nil {
			return 0, fmt.Errorf("encode node info %s: %w", info.NodeGUID, err)
		}
		sharpInfo, err := jsonMap(info.SharpInfo)
		if err != nil {
			return 0, fmt.Errorf("encode sharp info %s: %w", info.NodeGUID, err)
		}
		switchInfo, err := jsonMap(info.SwitchInfo)
		if err != nil {
			return 0, fmt.Errorf("encode switch info %s: %w", info.NodeGUID, err)
		}
		_, err = tx.ExecContext(ctx, `
			INSERT INTO nodes_info(node_id, serial_number, part_number, revision, product_name, sharp_info, switch_info, raw)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
		`, nodeID, info.SerialNumber, info.PartNumber, info.Revision, info.ProductName, sharpInfo, switchInfo, raw)
		if err != nil {
			return 0, fmt.Errorf("insert node info %s: %w", info.NodeGUID, err)
		}
	}

	for _, port := range parsed.Ports {
		nodeID, ok := nodeIDs[normalizeGUID(port.NodeGUID)]
		if !ok {
			return 0, fmt.Errorf("port %s references unknown node %s", port.ExternalID, port.NodeGUID)
		}
		raw, err := jsonMap(port.Raw)
		if err != nil {
			return 0, fmt.Errorf("encode port %s: %w", port.ExternalID, err)
		}
		_, err = tx.ExecContext(ctx, `
			INSERT INTO ports(log_id, node_id, external_id, node_guid, port_guid, port_num, name, lid, state, physical_state, speed_active, width_active, raw)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13)
		`, logID, nodeID, port.ExternalID, port.NodeGUID, port.PortGUID, port.PortNum, port.Name, port.LID, port.State, port.PhysicalState, port.SpeedActive, port.WidthActive, raw)
		if err != nil {
			return 0, fmt.Errorf("insert port %s: %w", port.ExternalID, err)
		}
	}

	if err := tx.Commit(); err != nil {
		return 0, fmt.Errorf("commit log: %w", err)
	}
	return logID, nil
}

func (s Store) SaveFailedLog(ctx context.Context, path, message string, duration time.Duration) (int64, error) {
	var logID int64
	err := s.db.QueryRowContext(ctx, `
		INSERT INTO logs(file_path, status, error_message, parsed_at, parse_duration_ms)
		VALUES ($1, 'failed', $2, now(), $3)
		RETURNING id
	`, path, message, duration.Milliseconds()).Scan(&logID)
	if err != nil {
		return 0, fmt.Errorf("insert failed log: %w", err)
	}
	return logID, nil
}

func (s Store) GetLog(ctx context.Context, id int64) (domain.LogMeta, error) {
	var meta domain.LogMeta
	var errorMessage sql.NullString
	var parsedAt sql.NullTime
	err := s.db.QueryRowContext(ctx, `
		SELECT id, file_path, status, error_message, nodes_count, ports_count, upload_time, parsed_at, parse_duration_ms
		FROM logs
		WHERE id = $1
	`, id).Scan(&meta.ID, &meta.FilePath, &meta.Status, &errorMessage, &meta.NodesCount, &meta.PortsCount, &meta.UploadTime, &parsedAt, &meta.ParseDurationMS)
	if errors.Is(err, sql.ErrNoRows) {
		return domain.LogMeta{}, ErrNotFound
	}
	if err != nil {
		return domain.LogMeta{}, fmt.Errorf("select log: %w", err)
	}
	meta.ErrorMessage = errorMessage.String
	if parsedAt.Valid {
		meta.ParsedAt = &parsedAt.Time
	}
	return meta, nil
}

func (s Store) GetNode(ctx context.Context, id int64) (domain.Node, error) {
	node, err := s.getNode(ctx, id)
	if err != nil {
		return domain.Node{}, err
	}

	info, err := s.getNodeInfo(ctx, id)
	if err != nil && !errors.Is(err, ErrNotFound) {
		return domain.Node{}, err
	}
	if err == nil {
		node.Info = &info
	}

	ports, err := s.GetPortsByNode(ctx, id)
	if err != nil {
		return domain.Node{}, err
	}
	node.Ports = ports
	return node, nil
}

func (s Store) getNode(ctx context.Context, id int64) (domain.Node, error) {
	var node domain.Node
	var raw []byte
	err := s.db.QueryRowContext(ctx, `
		SELECT id, log_id, external_id, name, type, num_ports, system_image_guid, node_guid, port_guid, raw
		FROM nodes
		WHERE id = $1
	`, id).Scan(&node.ID, &node.LogID, &node.ExternalID, &node.Name, &node.Type, &node.NumPorts, &node.SystemImageGUID, &node.NodeGUID, &node.PortGUID, &raw)
	if errors.Is(err, sql.ErrNoRows) {
		return domain.Node{}, ErrNotFound
	}
	if err != nil {
		return domain.Node{}, fmt.Errorf("select node: %w", err)
	}
	node.Raw = decodeMap(raw)
	return node, nil
}

func (s Store) getNodeInfo(ctx context.Context, nodeID int64) (domain.NodeInfo, error) {
	var info domain.NodeInfo
	var raw, sharpInfo, switchInfo []byte
	err := s.db.QueryRowContext(ctx, `
		SELECT id, node_id, serial_number, part_number, revision, product_name, sharp_info, switch_info, raw
		FROM nodes_info
		WHERE node_id = $1
	`, nodeID).Scan(&info.ID, &info.NodeID, &info.SerialNumber, &info.PartNumber, &info.Revision, &info.ProductName, &sharpInfo, &switchInfo, &raw)
	if errors.Is(err, sql.ErrNoRows) {
		return domain.NodeInfo{}, ErrNotFound
	}
	if err != nil {
		return domain.NodeInfo{}, fmt.Errorf("select node info: %w", err)
	}
	info.Raw = decodeMap(raw)
	info.SharpInfo = decodeMap(sharpInfo)
	info.SwitchInfo = decodeMap(switchInfo)
	return info, nil
}

func (s Store) GetPortsByNode(ctx context.Context, nodeID int64) ([]domain.Port, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT id, log_id, node_id, external_id, node_guid, port_guid, port_num, name, lid, state, physical_state, speed_active, width_active, raw
		FROM ports
		WHERE node_id = $1
		ORDER BY port_num
	`, nodeID)
	if err != nil {
		return nil, fmt.Errorf("select ports: %w", err)
	}
	defer rows.Close()

	var ports []domain.Port
	for rows.Next() {
		var port domain.Port
		var raw []byte
		if err := rows.Scan(&port.ID, &port.LogID, &port.NodeID, &port.ExternalID, &port.NodeGUID, &port.PortGUID, &port.PortNum, &port.Name, &port.LID, &port.State, &port.PhysicalState, &port.SpeedActive, &port.WidthActive, &raw); err != nil {
			return nil, fmt.Errorf("scan port: %w", err)
		}
		port.Raw = decodeMap(raw)
		ports = append(ports, port)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("read ports: %w", err)
	}
	return ports, nil
}

func (s Store) GetTopology(ctx context.Context, logID int64) (domain.Topology, error) {
	if _, err := s.GetLog(ctx, logID); err != nil {
		return domain.Topology{}, err
	}

	rows, err := s.db.QueryContext(ctx, `
		SELECT n.id, n.external_id, n.name, n.type, COUNT(p.id) AS ports_count
		FROM nodes n
		LEFT JOIN ports p ON p.node_id = n.id
		WHERE n.log_id = $1
		GROUP BY n.id, n.external_id, n.name, n.type
		ORDER BY n.type, n.name, n.id
	`, logID)
	if err != nil {
		return domain.Topology{}, fmt.Errorf("select topology: %w", err)
	}
	defer rows.Close()

	topology := domain.Topology{LogID: logID}
	groups := map[string][]int64{
		"host":    {},
		"switch":  {},
		"unknown": {},
	}
	for rows.Next() {
		var node domain.TopologyNode
		if err := rows.Scan(&node.ID, &node.ExternalID, &node.Name, &node.Type, &node.PortsCount); err != nil {
			return domain.Topology{}, fmt.Errorf("scan topology node: %w", err)
		}
		topology.Nodes = append(topology.Nodes, node)
		if _, ok := groups[node.Type]; !ok {
			groups[node.Type] = nil
		}
		groups[node.Type] = append(groups[node.Type], node.ID)
	}
	if err := rows.Err(); err != nil {
		return domain.Topology{}, fmt.Errorf("read topology: %w", err)
	}

	groupOrder := []string{"host", "switch", "unknown"}
	for _, groupType := range groupOrder {
		topology.Groups = append(topology.Groups, domain.TopologyGroup{
			Name:    groupName(groupType),
			Type:    groupType,
			NodeIDs: groups[groupType],
		})
	}
	return topology, nil
}

func groupName(groupType string) string {
	switch groupType {
	case "host":
		return "hosts"
	case "switch":
		return "switches"
	default:
		return "unknown"
	}
}

func jsonMap(value map[string]string) ([]byte, error) {
	if len(value) == 0 {
		value = map[string]string{}
	}
	return json.Marshal(value)
}

func decodeMap(raw []byte) map[string]string {
	if len(raw) == 0 {
		return nil
	}
	var value map[string]string
	if err := json.Unmarshal(raw, &value); err != nil {
		return nil
	}
	if len(value) == 0 {
		return nil
	}
	return value
}

func normalizeGUID(value string) string {
	value = strings.ToLower(strings.TrimSpace(value))
	value = strings.TrimPrefix(value, "0x")
	return value
}
