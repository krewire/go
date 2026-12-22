//go:build linux

package unix

import (
	"errors"
	"syscall"
	"testing"
	"unsafe"
)

// The kernel ABI values below are pinned so an edit to this package cannot
// silently change what the sandbox hands to the kernel.
func TestABIValues(t *testing.T) {
	for name, c := range map[string][2]uint64{
		"CLOSE_RANGE_CLOEXEC":        {CLOSE_RANGE_CLOEXEC, 0x4},
		"CLONE_NEWCGROUP":            {CLONE_NEWCGROUP, 0x2000000},
		"CGROUP2_SUPER_MAGIC":        {CGROUP2_SUPER_MAGIC, 0x63677270},
		"PR_SET_NO_NEW_PRIVS":        {PR_SET_NO_NEW_PRIVS, 38},
		"PR_GET_NO_NEW_PRIVS":        {PR_GET_NO_NEW_PRIVS, 39},
		"PR_CAP_AMBIENT":             {PR_CAP_AMBIENT, 47},
		"LINUX_CAPABILITY_VERSION_3": {LINUX_CAPABILITY_VERSION_3, 0x20080522},
		"SECCOMP_RET_KILL_PROCESS":   {SECCOMP_RET_KILL_PROCESS, 0x80000000},
		"SECCOMP_RET_ERRNO":          {SECCOMP_RET_ERRNO, 0x50000},
		"SECCOMP_RET_ALLOW":          {SECCOMP_RET_ALLOW, 0x7fff0000},
		"AUDIT_ARCH_X86_64":          {AUDIT_ARCH_X86_64, 0xc000003e},
		"AUDIT_ARCH_AARCH64":         {AUDIT_ARCH_AARCH64, 0xc00000b7},
	} {
		if c[0] != c[1] {
			t.Errorf("%s = %#x, want %#x", name, c[0], c[1])
		}
	}
	for name, sz := range map[string][2]uintptr{
		"CapUserHeader": {unsafe.Sizeof(CapUserHeader{}), 8},
		"CapUserData":   {unsafe.Sizeof(CapUserData{}), 12},
		"SockFilter":    {unsafe.Sizeof(SockFilter{}), 8},
	} {
		if sz[0] != sz[1] {
			t.Errorf("sizeof(%s) = %d, want %d", name, sz[0], sz[1])
		}
	}
}

func TestPrlimitReadsOwnLimit(t *testing.T) {
	var want syscall.Rlimit
	if err := syscall.Getrlimit(RLIMIT_NOFILE, &want); err != nil {
		t.Fatal(err)
	}
	var got Rlimit
	if err := Prlimit(0, RLIMIT_NOFILE, nil, &got); err != nil {
		t.Fatalf("Prlimit: %v", err)
	}
	if got != want {
		t.Fatalf("Prlimit(NOFILE) = %+v, want %+v", got, want)
	}
}

func TestPrctlGetNoNewPrivs(t *testing.T) {
	if err := Prctl(PR_GET_NO_NEW_PRIVS, 0, 0, 0, 0); err != nil {
		t.Fatalf("prctl(PR_GET_NO_NEW_PRIVS): %v", err)
	}
	if err := Prctl(-1, 0, 0, 0, 0); !errors.Is(err, syscall.EINVAL) {
		t.Fatalf("prctl(-1) = %v, want EINVAL", err)
	}
}

func TestCloseRangeEmptyRange(t *testing.T) {
	// A range above every open descriptor: success, or ENOSYS on kernels
	// older than 5.9 and on architectures without a syscall number here.
	err := CloseRange(1<<20, 1<<20+8, CLOSE_RANGE_CLOEXEC)
	if err != nil && !errors.Is(err, syscall.ENOSYS) {
		t.Fatalf("CloseRange: %v", err)
	}
}

func TestIfreqLoopbackFlags(t *testing.T) {
	if _, err := NewIfreq("an-interface-name-too-long"); err == nil {
		t.Fatal("NewIfreq accepted a name longer than IFNAMSIZ-1")
	}
	fd, err := Socket(AF_INET, SOCK_DGRAM|SOCK_CLOEXEC, 0)
	if err != nil {
		t.Skipf("socket: %v", err)
	}
	defer Close(fd)
	ifr, err := NewIfreq("lo")
	if err != nil {
		t.Fatal(err)
	}
	if err := IoctlIfreq(fd, SIOCGIFFLAGS, ifr); err != nil {
		t.Skipf("SIOCGIFFLAGS(lo): %v", err)
	}
	if ifr.Uint16()&syscall.IFF_LOOPBACK == 0 {
		t.Fatalf("lo flags %#x lack IFF_LOOPBACK", ifr.Uint16())
	}
	ifr.SetUint16(0xbeef)
	if ifr.Uint16() != 0xbeef {
		t.Fatal("SetUint16/Uint16 round trip failed")
	}
}
