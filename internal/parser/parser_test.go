package parser

import (
	"archive/zip"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestParseDirectory(t *testing.T) {
	dir := t.TempDir()
	dbCSV := `START_NODES
NodeDesc,NumPorts,NodeType,ClassVersion,BaseVersion,SystemImageGUID,NodeGUID,PortGUID
"HOST_1",1,1,1,1,0xhost1,0xhost1,0xhost1
"SWITCH_1",65,2,1,1,0xswitch1,0xswitch1,0xswitch1
END_NODES

START_PORTS
NodeGuid,PortGuid,PortNum,LID,PortPhyState,PortState,LinkSpeedActv,LinkWidthActv
0xhost1,0xhost1,1,1,5,4,2048,2
0xswitch1,0xswitch1,1,0,5,4,2052,2
END_PORTS

START_SYSTEM_GENERAL_INFORMATION
NodeGuid,SerialNumber,PartNumber,Revision,ProductName
0xswitch1,SOS123,MMM-MAV,AA,"Gorilla"
END_SYSTEM_GENERAL_INFORMATION
`
	sharp := `-------------------------------------------------------------------------------------------
SW_GUID=switch1
-------------------------------------------------------------------------------------------
endianness = 10
enable_endianness_per_job = 0
`
	writeTestFile(t, filepath.Join(dir, "ibdiagnet2.db_csv"), dbCSV)
	writeTestFile(t, filepath.Join(dir, "ibdiagnet2.sharp_an_info"), sharp)

	parsed, _, err := New(dir).ParsePath(context.Background(), ".")
	if err != nil {
		t.Fatalf("ParsePath() error = %v", err)
	}
	if len(parsed.Nodes) != 2 {
		t.Fatalf("nodes count = %d, want 2", len(parsed.Nodes))
	}
	if len(parsed.Ports) != 2 {
		t.Fatalf("ports count = %d, want 2", len(parsed.Ports))
	}
	if len(parsed.Infos) != 1 {
		t.Fatalf("infos count = %d, want 1", len(parsed.Infos))
	}
	if parsed.Infos[0].ProductName != "Gorilla" {
		t.Fatalf("product name = %q, want Gorilla", parsed.Infos[0].ProductName)
	}
	if parsed.Infos[0].SharpInfo["endianness"] != "10" {
		t.Fatalf("sharp info was not merged")
	}
}

func TestParseBrokenCSV(t *testing.T) {
	dir := t.TempDir()
	writeTestFile(t, filepath.Join(dir, "broken.db_csv"), `START_NODES
NodeDesc,NodeGUID
"HOST_1",0xhost1
`)

	_, _, err := New(dir).ParsePath(context.Background(), "broken.db_csv")
	if err == nil {
		t.Fatal("ParsePath() error = nil, want error")
	}
}

func TestRejectPathOutsideData(t *testing.T) {
	dir := t.TempDir()
	outside := filepath.Join(t.TempDir(), "outside.db_csv")
	writeTestFile(t, outside, validDBCSV())

	_, _, err := New(dir).ParsePath(context.Background(), outside)
	if err == nil {
		t.Fatal("ParsePath() error = nil, want path validation error")
	}
	if !strings.Contains(err.Error(), "inside") {
		t.Fatalf("ParsePath() error = %q, want data directory validation", err.Error())
	}
}

func TestParseZipArchive(t *testing.T) {
	dir := t.TempDir()
	archivePath := filepath.Join(dir, "logs.zip")
	writeZip(t, archivePath, map[string]string{
		"ibdiagnet2.db_csv":        validDBCSV(),
		"ibdiagnet2.sharp_an_info": validSharpInfo(),
	})

	parsed, _, err := New(dir).ParsePath(context.Background(), "logs.zip")
	if err != nil {
		t.Fatalf("ParsePath() error = %v", err)
	}
	if len(parsed.Nodes) != 2 {
		t.Fatalf("nodes count = %d, want 2", len(parsed.Nodes))
	}
	if len(parsed.Ports) != 2 {
		t.Fatalf("ports count = %d, want 2", len(parsed.Ports))
	}
	if len(parsed.Infos) != 1 {
		t.Fatalf("infos count = %d, want 1", len(parsed.Infos))
	}
}

func TestCreatesUnknownNodeForIncompleteObject(t *testing.T) {
	dir := t.TempDir()
	dbCSV := `START_NODES
NodeDesc,NumPorts,NodeType,ClassVersion,BaseVersion,SystemImageGUID,NodeGUID,PortGUID
"HOST_1",1,1,1,1,0xhost1,0xhost1,0xhost1
END_NODES

START_PORTS
NodeGuid,PortGuid,PortNum,LID,PortPhyState,PortState,LinkSpeedActv,LinkWidthActv
0xhost1,0xhost1,1,1,5,4,2048,2
0xmissing,0xmissing,7,0,5,4,2048,2
END_PORTS
`
	writeTestFile(t, filepath.Join(dir, "partial.db_csv"), dbCSV)

	parsed, _, err := New(dir).ParsePath(context.Background(), "partial.db_csv")
	if err != nil {
		t.Fatalf("ParsePath() error = %v", err)
	}

	var found bool
	for _, node := range parsed.Nodes {
		if node.NodeGUID == "0xmissing" && node.Type == "unknown" {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("unknown placeholder node was not created: %+v", parsed.Nodes)
	}
}

func writeTestFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatalf("write test file: %v", err)
	}
}

func writeZip(t *testing.T, path string, files map[string]string) {
	t.Helper()

	archive, err := os.Create(path)
	if err != nil {
		t.Fatalf("create zip: %v", err)
	}
	defer archive.Close()

	writer := zip.NewWriter(archive)
	for name, content := range files {
		file, err := writer.Create(name)
		if err != nil {
			t.Fatalf("create zip file %s: %v", name, err)
		}
		if _, err := file.Write([]byte(content)); err != nil {
			t.Fatalf("write zip file %s: %v", name, err)
		}
	}
	if err := writer.Close(); err != nil {
		t.Fatalf("close zip: %v", err)
	}
}

func validDBCSV() string {
	return `START_NODES
NodeDesc,NumPorts,NodeType,ClassVersion,BaseVersion,SystemImageGUID,NodeGUID,PortGUID
"HOST_1",1,1,1,1,0xhost1,0xhost1,0xhost1
"SWITCH_1",65,2,1,1,0xswitch1,0xswitch1,0xswitch1
END_NODES

START_PORTS
NodeGuid,PortGuid,PortNum,LID,PortPhyState,PortState,LinkSpeedActv,LinkWidthActv
0xhost1,0xhost1,1,1,5,4,2048,2
0xswitch1,0xswitch1,1,0,5,4,2052,2
END_PORTS

START_SYSTEM_GENERAL_INFORMATION
NodeGuid,SerialNumber,PartNumber,Revision,ProductName
0xswitch1,SOS123,MMM-MAV,AA,"Gorilla"
END_SYSTEM_GENERAL_INFORMATION
`
}

func validSharpInfo() string {
	return `-------------------------------------------------------------------------------------------
SW_GUID=switch1
-------------------------------------------------------------------------------------------
endianness = 10
enable_endianness_per_job = 0
`
}
