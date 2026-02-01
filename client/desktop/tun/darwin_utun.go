//go:build darwin
// +build darwin

package tun

/*
#include <sys/socket.h>
#include <sys/ioctl.h>
#include <sys/kern_control.h>
#include <sys/sys_domain.h>
#include <net/if_utun.h>
#include <string.h>
#include <unistd.h>
#include <errno.h>

#define UTUN_CONTROL_NAME "com.apple.net.utun_control"

// openUtunDevice creates a utun device and returns the fd and unit number.
// Returns -1 on error, sets errno appropriately.
static int openUtunDevice(int *unit) {
    int fd = socket(PF_SYSTEM, SOCK_DGRAM, SYSPROTO_CONTROL);
    if (fd < 0) {
        return -1;
    }

    struct ctl_info ctlInfo;
    memset(&ctlInfo, 0, sizeof(ctlInfo));
    strncpy(ctlInfo.ctl_name, UTUN_CONTROL_NAME, sizeof(ctlInfo.ctl_name) - 1);

    if (ioctl(fd, CTLIOCGINFO, &ctlInfo) < 0) {
        close(fd);
        return -1;
    }

    struct sockaddr_ctl sc;
    memset(&sc, 0, sizeof(sc));
    sc.sc_id = ctlInfo.ctl_id;
    sc.sc_len = sizeof(sc);
    sc.sc_family = AF_SYSTEM;
    sc.ss_sysaddr = AF_SYS_CONTROL;
    sc.sc_unit = 0; // 0 means kernel assigns next available unit

    if (connect(fd, (struct sockaddr *)&sc, sizeof(sc)) < 0) {
        close(fd);
        return -1;
    }

    // Get the assigned unit number
    socklen_t len = sizeof(sc);
    if (getsockname(fd, (struct sockaddr *)&sc, &len) < 0) {
        close(fd);
        return -1;
    }

    *unit = sc.sc_unit;
    return fd;
}
*/
import "C"

import (
	"fmt"
	"unsafe"

	"golang.org/x/sys/unix"
)

// utun packet header size (4 bytes for protocol family)
const utunHeaderSize = 4

// Protocol family constants
const (
	pfInet  = unix.AF_INET
	pfInet6 = unix.AF_INET6
)

// openUtun creates a utun device and returns the file descriptor and interface name.
func openUtun() (int, string, error) {
	var unit C.int
	fd := C.openUtunDevice(&unit)
	if fd < 0 {
		return -1, "", fmt.Errorf("failed to open utun device")
	}

	name := fmt.Sprintf("utun%d", int(unit))
	return int(fd), name, nil
}

// closeUtun closes the utun file descriptor.
func closeUtun(fd int) error {
	return unix.Close(fd)
}

// readUtun reads a packet from the utun device.
// The returned data does NOT include the 4-byte header.
func readUtun(fd int, buf []byte) (int, error) {
	// Read into a temporary buffer that includes header space
	tmpBuf := make([]byte, len(buf)+utunHeaderSize)
	n, err := unix.Read(fd, tmpBuf)
	if err != nil {
		return 0, err
	}

	if n < utunHeaderSize {
		return 0, fmt.Errorf("packet too short: %d bytes", n)
	}

	// Copy payload (skip 4-byte header)
	payloadLen := n - utunHeaderSize
	copy(buf, tmpBuf[utunHeaderSize:n])
	return payloadLen, nil
}

// writeUtun writes a packet to the utun device.
// The packet must be a raw IP packet (IPv4 or IPv6).
func writeUtun(fd int, packet []byte) (int, error) {
	if len(packet) == 0 {
		return 0, fmt.Errorf("empty packet")
	}

	// Determine protocol family from IP version
	var pf uint32
	version := packet[0] >> 4
	switch version {
	case 4:
		pf = pfInet
	case 6:
		pf = pfInet6
	default:
		return 0, fmt.Errorf("unknown IP version: %d", version)
	}

	// Prepend 4-byte header with protocol family (network byte order on macOS)
	buf := make([]byte, utunHeaderSize+len(packet))
	*(*uint32)(unsafe.Pointer(&buf[0])) = pf
	copy(buf[utunHeaderSize:], packet)

	n, err := unix.Write(fd, buf)
	if err != nil {
		return 0, err
	}

	// Return actual payload bytes written
	if n < utunHeaderSize {
		return 0, fmt.Errorf("write too short: %d bytes", n)
	}
	return n - utunHeaderSize, nil
}
