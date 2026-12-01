//go:build linux

package resolver

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"unsafe"
)

// Linux sandboxing uses Landlock (kernel 5.13+). Landlock restricts the
// calling thread and everything it execs, so the resolver runs the
// command through a helper: it re-executes its own binary
// (/proc/self/exe) with the policy in the environment, and this
// package's init applies the ruleset and execs the real command. Any
// binary that links the resolver carries the helper.

const (
	sandboxHelperEnv = "LKI_SANDBOX_HELPER"
	sandboxPolicyEnv = "LKI_SANDBOX_POLICY"

	sysLandlockCreateRuleset = 444
	sysLandlockAddRule       = 445
	sysLandlockRestrictSelf  = 446

	landlockCreateRulesetVersion = 1 << 0
	landlockRulePathBeneath      = 1
	prSetNoNewPrivs              = 38

	// O_PATH (not exported by package syscall); 0x200000 on amd64,
	// arm64, arm, 386, riscv64, ppc64 and s390x.
	oPath = 0x200000
)

// Landlock filesystem access rights, by the ABI that introduced them.
const (
	llExecute    = 1 << 0
	llWriteFile  = 1 << 1
	llReadFile   = 1 << 2
	llReadDir    = 1 << 3
	llRemoveDir  = 1 << 4
	llRemoveFile = 1 << 5
	llMakeChar   = 1 << 6
	llMakeDir    = 1 << 7
	llMakeReg    = 1 << 8
	llMakeSock   = 1 << 9
	llMakeFifo   = 1 << 10
	llMakeBlock  = 1 << 11
	llMakeSym    = 1 << 12
	llRefer      = 1 << 13 // ABI 2
	llTruncate   = 1 << 14 // ABI 3
	llIoctlDev   = 1 << 15 // ABI 5

	llNetBindTCP    = 1 << 0 // ABI 4
	llNetConnectTCP = 1 << 1 // ABI 4

	llFileRights = llExecute | llWriteFile | llReadFile | llTruncate | llIoctlDev
	llReadRights = llExecute | llReadFile | llReadDir
)

type landlockRulesetAttr struct {
	handledAccessFS  uint64
	handledAccessNet uint64
}

// landlockPathBeneathAttr mirrors the kernel's packed struct: a u64
// followed by an s32, 12 bytes.
type landlockPathBeneathAttr [12]byte

func pathBeneath(allowed uint64, fd int) landlockPathBeneathAttr {
	var a landlockPathBeneathAttr
	*(*uint64)(unsafe.Pointer(&a[0])) = allowed
	*(*int32)(unsafe.Pointer(&a[8])) = int32(fd)
	return a
}

func landlockABI() int {
	v, _, errno := syscall.Syscall(sysLandlockCreateRuleset, 0, 0, landlockCreateRulesetVersion)
	if errno != 0 {
		return 0
	}
	return int(v)
}

func fsRightsForABI(abi int) uint64 {
	r := uint64(llExecute | llWriteFile | llReadFile | llReadDir | llRemoveDir | llRemoveFile |
		llMakeChar | llMakeDir | llMakeReg | llMakeSock | llMakeFifo | llMakeBlock | llMakeSym)
	if abi >= 2 {
		r |= llRefer
	}
	if abi >= 3 {
		r |= llTruncate
	}
	if abi >= 5 {
		r |= llIoctlDev
	}
	return r
}

var (
	landlockOnce sync.Once
	landlockVer  int
)

func platformSandbox(rc *ResolvedCommand, p SandboxPolicy) (*ResolvedCommand, string) {
	landlockOnce.Do(func() { landlockVer = landlockABI() })
	if landlockVer < 1 {
		return nil, "Landlock is not available (kernel 5.13+ with Landlock enabled is required)"
	}
	pol, err := json.Marshal(p)
	if err != nil {
		return nil, err.Error()
	}
	out := *rc
	out.Args = append([]string{"/proc/self/exe"}, rc.Args...)
	out.Env = withEnv(withEnv(rc.Env, sandboxHelperEnv, "1"), sandboxPolicyEnv, string(pol))
	out.Sandboxed = true
	if landlockVer < 4 && !p.Network {
		out.SandboxNote = fmt.Sprintf("Landlock ABI %d can't restrict network; network is not fenced", landlockVer)
	}
	return &out, ""
}

func init() {
	if os.Getenv(sandboxHelperEnv) != "1" {
		return
	}
	// Landlock and no_new_privs apply to this thread; exec from it.
	runtime.LockOSThread()
	err := runSandboxHelper()
	fmt.Fprintf(os.Stderr, "lki-sandbox: %v\n", err)
	os.Exit(126)
}

// runSandboxHelper applies the policy and execs os.Args[1:]. It returns
// only on failure.
func runSandboxHelper() error {
	if len(os.Args) < 2 {
		return fmt.Errorf("no command")
	}
	var p SandboxPolicy
	if err := json.Unmarshal([]byte(os.Getenv(sandboxPolicyEnv)), &p); err != nil {
		return fmt.Errorf("policy: %w", err)
	}
	var env []string
	for _, e := range os.Environ() {
		if !strings.HasPrefix(e, sandboxHelperEnv+"=") && !strings.HasPrefix(e, sandboxPolicyEnv+"=") {
			env = append(env, e)
		}
	}
	if err := applyLandlock(p); err != nil {
		return err
	}
	return syscall.Exec(os.Args[1], os.Args[1:], env)
}

func applyLandlock(p SandboxPolicy) error {
	abi := landlockABI()
	if abi < 1 {
		return fmt.Errorf("Landlock is not available")
	}
	all := fsRightsForABI(abi)
	attr := landlockRulesetAttr{handledAccessFS: all}
	size := unsafe.Sizeof(attr.handledAccessFS)
	if abi >= 4 {
		size = unsafe.Sizeof(attr)
		if !p.Network {
			attr.handledAccessNet = llNetBindTCP | llNetConnectTCP
		}
	}
	fd, _, errno := syscall.Syscall(sysLandlockCreateRuleset, uintptr(unsafe.Pointer(&attr)), size, 0)
	if errno != 0 {
		return fmt.Errorf("landlock_create_ruleset: %v", errno)
	}
	ruleset := int(fd)
	defer syscall.Close(ruleset)

	add := func(path string, rights uint64) error {
		f, err := syscall.Open(path, oPath|syscall.O_CLOEXEC, 0)
		if err != nil {
			if err == syscall.ENOENT {
				return nil
			}
			return fmt.Errorf("open %s: %w", path, err)
		}
		defer syscall.Close(f)
		var st syscall.Stat_t
		if err := syscall.Fstat(f, &st); err == nil && st.Mode&syscall.S_IFMT != syscall.S_IFDIR {
			rights &= llFileRights
		}
		rights &= all
		attr := pathBeneath(rights, f)
		if _, _, errno := syscall.Syscall6(sysLandlockAddRule, uintptr(ruleset), landlockRulePathBeneath,
			uintptr(unsafe.Pointer(&attr[0])), 0, 0, 0); errno != 0 {
			return fmt.Errorf("landlock_add_rule %s: %v", path, errno)
		}
		return nil
	}

	// Reads: everything, or every top-level directory except the one
	// holding ReadDeny, then the allowed paths beneath it.
	entries, err := os.ReadDir("/")
	if err != nil {
		return err
	}
	if p.ReadDeny == "" {
		entries = nil
		if err := add("/", llReadRights); err != nil {
			return err
		}
	}
	for _, e := range entries {
		top := "/" + e.Name()
		if p.ReadDeny != "" && (p.ReadDeny == top || strings.HasPrefix(p.ReadDeny, top+"/")) {
			if p.ReadDeny != top {
				// Keep the siblings of ReadDeny's ancestors readable.
				if err := addSiblings(add, top, p.ReadDeny); err != nil {
					return err
				}
			}
			continue
		}
		if err := add(top, llReadRights); err != nil {
			return err
		}
	}
	for _, a := range p.ReadAllow {
		if err := add(a, llReadRights); err != nil {
			return err
		}
	}
	for _, d := range p.WriteDirs {
		if err := add(d, all); err != nil {
			return err
		}
	}
	for _, dev := range []string{"/dev/null", "/dev/tty", "/dev/zero"} {
		if err := add(dev, llReadFile|llWriteFile|llTruncate|llIoctlDev); err != nil {
			return err
		}
	}

	if _, _, errno := syscall.RawSyscall6(syscall.SYS_PRCTL, prSetNoNewPrivs, 1, 0, 0, 0, 0); errno != 0 {
		return fmt.Errorf("prctl(PR_SET_NO_NEW_PRIVS): %v", errno)
	}
	if _, _, errno := syscall.Syscall(sysLandlockRestrictSelf, uintptr(ruleset), 0, 0); errno != 0 {
		return fmt.Errorf("landlock_restrict_self: %v", errno)
	}
	return nil
}

// addSiblings grants reads on everything along the path from top down to
// deny except deny itself and its ancestors: with deny = /home/u, the
// other entries of /home stay readable.
func addSiblings(add func(string, uint64) error, top, deny string) error {
	dir := top
	for dir != deny {
		entries, err := os.ReadDir(dir)
		if err != nil {
			return nil // unreadable: nothing to grant
		}
		next := ""
		for _, e := range entries {
			child := filepath.Join(dir, e.Name())
			if child == deny || strings.HasPrefix(deny, child+"/") {
				next = child
				continue
			}
			if err := add(child, llReadRights); err != nil {
				return err
			}
		}
		if next == "" {
			return nil
		}
		dir = next
	}
	return nil
}
