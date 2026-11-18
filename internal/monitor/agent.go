package monitor

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/dryaf/deploy/internal/config"
	"github.com/dryaf/deploy/internal/notification/protocol"
	"github.com/dryaf/deploy/internal/process"
	"github.com/dryaf/deploy/internal/safefs"
	"golang.org/x/sys/unix"
)

// AgentPolicy is the entire authority of a dedicated forced-command key. It
// never accepts paths, commands or policy replacements over that connection.
type AgentPolicy struct {
	ConfigHome string                         `json:"config_home,omitempty"`
	DataHome   string                         `json:"data_home,omitempty"`
	Version    int                            `json:"version"`
	Target     string                         `json:"target"`
	Probes     map[string]config.MonitorProbe `json:"probes"`
}
type AgentRequest struct {
	Version    int    `json:"version"`
	PolicyHash string `json:"policy_hash"`
	Nonce      string `json:"nonce"`
}
type AgentResponse struct {
	Version      int           `json:"version"`
	PolicyHash   string        `json:"policy_hash"`
	Nonce        string        `json:"nonce"`
	Observations []Observation `json:"observations"`
}

func (p AgentPolicy) Hash() string { return protocol.Hash(p) }
func (p AgentPolicy) Validate() error {
	for _, path := range []string{p.ConfigHome, p.DataHome} {
		if path != "" && !config.WorkerAbsolutePath(path) {
			return fmt.Errorf("agent XDG paths must be absolute")
		}
	}
	if p.Version != Version || !config.ValidInventoryName(p.Target) || len(p.Probes) > 64 {
		return fmt.Errorf("invalid monitor agent policy")
	}
	m := config.MonitorDeclaration{Targets: []string{p.Target}, Probes: p.Probes}
	for _, probe := range p.Probes {
		if probe.Server != p.Target || probe.Kind == "http" || strings.HasPrefix(probe.Path, "~/") {
			return fmt.Errorf("invalid agent observation")
		}
	}
	return config.NormalizeMonitor(&m)
}

func ServeAgent(ctx context.Context, policyFile string, in io.Reader, out io.Writer) error {
	if os.Getenv("SSH_ORIGINAL_COMMAND") != "collect" {
		return fmt.Errorf("monitor key permits only collect")
	}
	raw, err := readPrivate(policyFile, 64<<10)
	if err != nil {
		return err
	}
	var p AgentPolicy
	if err = safefs.DecodeJSON(raw, &p, 64<<10); err != nil {
		return err
	}
	if err = p.Validate(); err != nil {
		return err
	}
	var req AgentRequest
	if err = safefs.ReadJSON(in, &req, 4096); err != nil {
		return err
	}
	if req.Version != Version || req.PolicyHash != p.Hash() || !safefs.ValidID(req.Nonce, "n") {
		return fmt.Errorf("monitor agent policy pin or request invalid")
	}
	ctx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	response := CollectAgent(ctx, p)
	response.Nonce = req.Nonce
	return json.NewEncoder(out).Encode(response)
}

func CollectAgent(ctx context.Context, p AgentPolicy) AgentResponse {
	r := AgentResponse{Version: Version, PolicyHash: p.Hash()}
	r.Observations = append(r.Observations, hostObservation("host/"+p.Target))
	for name, probe := range p.Probes {
		o := Observation{Key: "probe/" + name, At: time.Now().UTC(), Reason: "ok", OK: true, Values: map[string]float64{}}
		var err error
		switch probe.Kind {
		case "disk":
			o.Values, err = diskValues(probe.Path)
		case "file", "sqlite":
			o.Values, err = fileValues(probe.Path, probe.Kind == "sqlite", o.At)
		case "service":
			o.OK, o.Reason, o.Values = serviceValues(ctx, probe.Unit, p)
		case "container":
			o.OK, o.Reason, o.Values = containerValues(ctx, probe.Container, p)
		default:
			err = fmt.Errorf("unsupported agent observation")
		}
		if err != nil {
			o.OK = false
			o.Values = nil
			o.Reason = "permission"
			if errors.Is(err, os.ErrNotExist) {
				o.Reason = "missing"
			}
		}
		r.Observations = append(r.Observations, o)
	}
	return r
}

func hostObservation(key string) Observation {
	o := Observation{Key: key, At: time.Now().UTC(), OK: true, Reason: "ok", Values: map[string]float64{}}
	stat, err := os.ReadFile("/proc/stat")
	if err != nil {
		o.OK = false
		o.Reason = "permission"
		return o
	}
	line := strings.SplitN(string(stat), "\n", 2)[0]
	fields := strings.Fields(line)
	if len(fields) < 5 || fields[0] != "cpu" {
		o.OK = false
		o.Reason = "invalid_response"
		return o
	}
	// Guest/guest_nice are already included in user/nice, respectively.
	for i := 1; i < len(fields) && i <= 8; i++ {
		n, e := strconv.ParseUint(fields[i], 10, 64)
		if e != nil {
			o.OK = false
			o.Reason = "invalid_response"
			return o
		}
		o.CPUTotal += n
		if i == 4 || i == 5 {
			o.CPUIdle += n
		}
	}
	boot, err := os.ReadFile("/proc/sys/kernel/random/boot_id")
	if err != nil {
		o.OK = false
		o.Reason = "permission"
		return o
	}
	o.BootID = strings.TrimSpace(string(boot))
	mem, err := os.ReadFile("/proc/meminfo")
	if err != nil {
		o.OK = false
		o.Reason = "permission"
		return o
	}
	var total, available float64
	for _, line := range strings.Split(string(mem), "\n") {
		f := strings.Fields(line)
		if len(f) >= 2 {
			n, _ := strconv.ParseFloat(f[1], 64)
			switch f[0] {
			case "MemTotal:":
				total = n
			case "MemAvailable:":
				available = n
			}
		}
	}
	if total <= 0 || available > total {
		o.OK = false
		o.Reason = "invalid_response"
		return o
	}
	o.Values["memory_percent"] = 100 * (total - available) / total
	disk, err := diskValues("/")
	if err != nil {
		o.OK = false
		o.Reason = "permission"
		return o
	}
	o.Values["disk_percent"] = disk["disk_percent"]
	o.Values["disk_free_bytes"] = disk["free_bytes"]
	o.Values["inode_percent"] = disk["inode_percent"]
	o.Values["memory_available_bytes"] = available * 1024
	if raw, e := os.ReadFile("/proc/uptime"); e == nil {
		fields := strings.Fields(string(raw))
		if len(fields) > 0 {
			if n, e := strconv.ParseFloat(fields[0], 64); e == nil {
				o.Values["uptime_seconds"] = n
			}
		}
	}
	if raw, e := os.ReadFile("/proc/loadavg"); e == nil {
		fields := strings.Fields(string(raw))
		if len(fields) > 0 {
			if n, e := strconv.ParseFloat(fields[0], 64); e == nil {
				o.Values["load_1"] = n
			}
		}
	}
	return o
}

func diskValues(path string) (map[string]float64, error) {
	// Open the full path without following symlinks, then stat the held inode.
	var f *os.File
	var err error
	if path == "/" {
		f, err = os.Open("/")
	} else {
		d, e := safefs.Open(path)
		if e != nil {
			return nil, e
		}
		defer d.Close()
		f = d.File()
	}
	if err != nil {
		return nil, err
	}
	if path == "/" {
		defer f.Close()
	}
	var st unix.Statfs_t
	if err = unix.Fstatfs(int(f.Fd()), &st); err != nil {
		return nil, err
	}
	if st.Blocks == 0 {
		return nil, fmt.Errorf("filesystem statistics unavailable")
	}
	used := float64(st.Blocks - st.Bfree)
	usable := used + float64(st.Bavail)
	percent := 0.0
	if usable > 0 {
		percent = 100 * used / usable
	}
	inodes := 0.0
	if st.Files > 0 {
		inodes = 100 * float64(st.Files-st.Ffree) / float64(st.Files)
	}
	return map[string]float64{"disk_percent": percent, "free_bytes": float64(st.Bavail) * float64(st.Bsize), "inode_percent": inodes}, nil
}

func observeFile(path string) (os.FileInfo, error) {
	d, err := safefs.Open(filepath.Dir(path))
	if err != nil {
		return nil, err
	}
	defer d.Close()
	f, err := d.Open(filepath.Base(path), os.O_RDONLY|unix.O_NONBLOCK, 0)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return nil, err
	}
	st, ok := info.Sys().(*syscall.Stat_t)
	if !ok || st.Uid != uint32(os.Getuid()) {
		return nil, fmt.Errorf("observation file is foreign")
	}
	return info, nil
}
func fileValues(path string, sqlite bool, now time.Time) (map[string]float64, error) {
	info, err := observeFile(path)
	if err != nil {
		return nil, err
	}
	age := now.Sub(info.ModTime()).Seconds()
	if age < 0 {
		age = 0
	}
	v := map[string]float64{"size_bytes": float64(info.Size()), "age_seconds": age}
	if sqlite {
		v["wal_bytes"] = 0
		wal, err := observeFile(path + "-wal")
		if err == nil {
			v["wal_bytes"] = float64(wal.Size())
		} else if !errors.Is(err, os.ErrNotExist) {
			return nil, err
		}
	}
	return v, nil
}

func commandOutput(ctx context.Context, policy AgentPolicy, name string, args ...string) ([]byte, error) {
	u, err := user.Current()
	if err != nil || !config.WorkerAbsolutePath(u.HomeDir) {
		return nil, fmt.Errorf("agent account unavailable")
	}
	cmd := exec.Command("/usr/bin/"+name, args...)
	cmd.Env = []string{"PATH=/usr/bin:/bin", "HOME=" + u.HomeDir, "USER=" + u.Username, "LOGNAME=" + u.Username, "LANG=C", "XDG_RUNTIME_DIR=/run/user/" + u.Uid}
	if policy.ConfigHome != "" {
		cmd.Env = append(cmd.Env, "XDG_CONFIG_HOME="+policy.ConfigHome)
	}
	if policy.DataHome != "" {
		cmd.Env = append(cmd.Env, "XDG_DATA_HOME="+policy.DataHome)
	}
	out := &boundedBuffer{Max: 64 << 10}
	cmd.Stdout = out
	cmd.Stderr = io.Discard
	cmd.WaitDelay = 250 * time.Millisecond
	if err := process.RunContext(ctx, cmd, 4*time.Second, 250*time.Millisecond); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}
func serviceValues(ctx context.Context, unit string, policy AgentPolicy) (bool, string, map[string]float64) {
	raw, err := commandOutput(ctx, policy, "systemctl", "--user", "show", "--no-pager", "--property=LoadState,ActiveState,SubState", "--", unit)
	if err != nil {
		return false, "unreachable", nil
	}
	fields := map[string]string{}
	for _, line := range strings.Split(string(raw), "\n") {
		k, v, ok := strings.Cut(line, "=")
		if ok {
			fields[k] = v
		}
	}
	if fields["LoadState"] != "loaded" {
		return false, "missing", map[string]float64{"running": 0, "healthy": 0}
	}
	ok := fields["ActiveState"] == "active" && (fields["SubState"] == "running" || fields["SubState"] == "exited")
	n := 0.0
	if ok {
		n = 1
	}
	reason := "ok"
	if !ok {
		reason = "not_running"
	}
	return ok, reason, map[string]float64{"running": n, "healthy": n}
}
func containerValues(ctx context.Context, name string, policy AgentPolicy) (bool, string, map[string]float64) {
	raw, err := commandOutput(ctx, policy, "podman", "container", "inspect", "--format", "{{json .State}}", "--", name)
	if err != nil {
		return false, "unreachable", nil
	}
	var state struct {
		Running bool
		Health  struct{ Status string }
	}
	if json.Unmarshal(raw, &state) != nil {
		return false, "invalid_response", nil
	}
	running, healthy := 0.0, 0.0
	reason := "not_running"
	if state.Running {
		running = 1
		healthy = 1
		reason = "ok"
		if state.Health.Status != "" && state.Health.Status != "healthy" {
			healthy = 0
			reason = "unhealthy"
		}
	}
	return running == 1 && healthy == 1, reason, map[string]float64{"running": running, "healthy": healthy}
}
