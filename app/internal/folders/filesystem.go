package folders

import "os"

type osDirectory struct{ file *os.File }

func openDirectory(path string) (Directory, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	return &osDirectory{file}, nil
}

func (directory *osDirectory) Read(count int) ([]Node, error) {
	entries, err := directory.file.ReadDir(count)
	nodes := make([]Node, 0, len(entries))
	for _, entry := range entries {
		node, infoErr := directoryNode(entry)
		if infoErr == nil {
			nodes = append(nodes, node)
		}
	}
	return nodes, err
}

func (directory *osDirectory) Close() error { return directory.file.Close() }
