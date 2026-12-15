package desktop

import (
	"os/exec"
	"strings"
	"testing"
)

func TestMirrorConfigurationTransaction(t *testing.T) {
	python, err := exec.LookPath("python3")
	if err != nil || strings.Contains(strings.ToLower(python), "windowsapps") {
		python, err = exec.LookPath("python")
	}
	if err != nil {
		t.Skip("requires Python 3")
	}
	fixture := `import os,sys,subprocess,stat,json
folder=sys.argv[1]
os.getuid=lambda: 0
os.O_NOFOLLOW=getattr(os,'O_NOFOLLOW',0)
os.lstat_original=os.lstat
def metadata(path):
    if path==folder: return os.stat_result((stat.S_IFDIR|0o700,0,0,0,0,0,0,0,0,0))
    return os.lstat_original(path)
os.lstat=metadata
mode='ok'
def mock(args,**kwargs):
    if args[-1]=='{{.ID}}': return b'engine'
    if args[-1]=='{{json .RegistryConfig.Mirrors}}':
        if mode=='restored': return b'[]'
        with open(folder+'/daemon.json') as file: return json.dumps(json.load(file).get('registry-mirrors',[])).encode()
    if args[-1]=='-q': return b'active' if mode=='busy' else b''
    if args[0]=='systemctl' and mode=='timeout': raise subprocess.TimeoutExpired(args,45)
    if args[0] not in ('dockerd','systemctl'): raise AssertionError(args)
    return b''
subprocess.check_output=mock
sys.argv=['test','https://example.invalid','']
`
	script := strings.Replace(mirrorScript, "folder = '/etc/docker'", "", 1)
	checks := `
raw=b'{"log-driver":"json-file"}'
with open(path,'wb') as output: output.write(raw)
mode='busy'
assert preview()[0]=='busy'
mode='ok'
expected='changed'
assert apply()=='changed' and read()==raw
expected=preview()[0]
mode='restored'
assert apply()=='restored' and read()==raw and not os.path.exists(lock)
mode='ok'
assert apply()=='ok' and preview()[0]=='same'
assert json.loads(read())=={'log-driver':'json-file','registry-mirrors':[mirror]}
assert any(name.endswith('.bak') for name in os.listdir(folder))
mirror='https://second.example.invalid'
expected=preview()[0]
mode='timeout'
try: apply()
except subprocess.TimeoutExpired: pass
assert os.path.isdir(lock)
`
	command := exec.CommandContext(t.Context(), python, "-I", "-c", fixture+script+checks, t.TempDir())
	if output, err := command.CombinedOutput(); err != nil {
		t.Fatalf("mirror transaction: %v %s", err, output)
	}
}
