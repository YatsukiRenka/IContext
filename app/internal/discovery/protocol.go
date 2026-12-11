package discovery

import (
	"strconv"
	"strings"
)

const maxPacketSize = 128

func validServerID(serverID string) bool {
	if len(serverID) == 0 || len(serverID) > 64 {
		return false
	}
	for index := range len(serverID) {
		if serverID[index] <= 32 || serverID[index] >= 127 {
			return false
		}
	}
	return true
}

func request(serverID string) string {
	return "ICONTEXT-DISCOVER v1 " + serverID
}

func reply(serverID string, gatewayPort int) string {
	return "ICONTEXT-HERE v1 " + serverID + " " + strconv.Itoa(gatewayPort)
}

func replyPort(packet []byte, serverID string) (uint16, bool) {
	if len(packet) > maxPacketSize {
		return 0, false
	}
	port, found := strings.CutPrefix(string(packet), "ICONTEXT-HERE v1 "+serverID+" ")
	if !found || len(port) == 0 || len(port) > 5 {
		return 0, false
	}
	for index := range len(port) {
		if port[index] < '0' || port[index] > '9' {
			return 0, false
		}
	}
	number, err := strconv.ParseUint(port, 10, 16)
	return uint16(number), err == nil && number != 0
}
