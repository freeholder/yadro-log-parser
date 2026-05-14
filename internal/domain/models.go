package domain

import "time"

type ParsedLog struct {
	Nodes []Node
	Ports []Port
	Infos []NodeInfo
}

type Node struct {
	ID              int64             `json:"id"`
	LogID           int64             `json:"log_id,omitempty"`
	ExternalID      string            `json:"external_id"`
	Name            string            `json:"name"`
	Type            string            `json:"type"`
	NumPorts        int               `json:"num_ports"`
	SystemImageGUID string            `json:"system_image_guid,omitempty"`
	NodeGUID        string            `json:"node_guid"`
	PortGUID        string            `json:"port_guid,omitempty"`
	Raw             map[string]string `json:"raw,omitempty"`
	Info            *NodeInfo         `json:"info,omitempty"`
	Ports           []Port            `json:"ports,omitempty"`
}

type Port struct {
	ID            int64             `json:"id"`
	LogID         int64             `json:"log_id,omitempty"`
	NodeID        int64             `json:"node_id"`
	ExternalID    string            `json:"external_id"`
	NodeGUID      string            `json:"node_guid"`
	PortGUID      string            `json:"port_guid,omitempty"`
	PortNum       int               `json:"port_num"`
	Name          string            `json:"name"`
	LID           string            `json:"lid,omitempty"`
	State         string            `json:"state,omitempty"`
	PhysicalState string            `json:"physical_state,omitempty"`
	SpeedActive   string            `json:"speed_active,omitempty"`
	WidthActive   string            `json:"width_active,omitempty"`
	Raw           map[string]string `json:"raw,omitempty"`
}

type NodeInfo struct {
	ID           int64             `json:"id,omitempty"`
	NodeID       int64             `json:"node_id,omitempty"`
	NodeGUID     string            `json:"node_guid,omitempty"`
	SerialNumber string            `json:"serial_number,omitempty"`
	PartNumber   string            `json:"part_number,omitempty"`
	Revision     string            `json:"revision,omitempty"`
	ProductName  string            `json:"product_name,omitempty"`
	SharpInfo    map[string]string `json:"sharp_info,omitempty"`
	SwitchInfo   map[string]string `json:"switch_info,omitempty"`
	Raw          map[string]string `json:"raw,omitempty"`
}

type LogMeta struct {
	ID              int64      `json:"id"`
	FilePath        string     `json:"file_path"`
	Status          string     `json:"status"`
	ErrorMessage    string     `json:"error_message,omitempty"`
	NodesCount      int        `json:"nodes_count"`
	PortsCount      int        `json:"ports_count"`
	UploadTime      time.Time  `json:"upload_time"`
	ParsedAt        *time.Time `json:"parsed_at,omitempty"`
	ParseDurationMS int64      `json:"parse_duration_ms"`
}

type Topology struct {
	LogID  int64           `json:"log_id"`
	Nodes  []TopologyNode  `json:"nodes"`
	Groups []TopologyGroup `json:"groups"`
}

type TopologyNode struct {
	ID         int64  `json:"id"`
	ExternalID string `json:"external_id"`
	Name       string `json:"name"`
	Type       string `json:"type"`
	PortsCount int    `json:"ports_count"`
}

type TopologyGroup struct {
	Name    string  `json:"name"`
	Type    string  `json:"type"`
	NodeIDs []int64 `json:"node_ids"`
}
