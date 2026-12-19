package install

import (
	"ehang.io/nps/lib/common"
	"ehang.io/nps/lib/version"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/c4milo/unpackit"
	"io"
	"io/ioutil"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"time"
)

const defaultUpdateRepo = "1091062720/nps"

// updateRepo controls where NPS/NPC check for releases and download update binaries.
// The default points at this repository so custom builds update from their own
// release channel instead of the upstream author's channel. It can be overridden
// at runtime with NPS_UPDATE_REPO (for example: owner/repo).
var updateRepo = defaultUpdateRepo

var validReleaseTag = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,127}$`)

// Release archives are several megabytes and GitHub can be slow from some
// regions, so downloads use a separate, much longer timeout than metadata calls.
var releaseDownloadClient = &http.Client{Timeout: 10 * time.Minute}

func init() {
	if v := strings.TrimSpace(os.Getenv("NPS_UPDATE_REPO")); v != "" {
		updateRepo = strings.Trim(v, "/")
	}
}

// UpdateRepo returns the GitHub repository used for release checks and updates.
func UpdateRepo() string {
	return strings.Trim(updateRepo, "/")
}

func releaseAPIURL() string {
	return "https://api.github.com/repos/" + UpdateRepo() + "/releases/latest"
}

func releasePageURL(tag string) string {
	return "https://github.com/" + UpdateRepo() + "/releases/tag/" + tag
}

func releaseDownloadURL(tag, filename string) string {
	return "https://github.com/" + UpdateRepo() + "/releases/download/" + tag + "/" + filename
}

// IsValidReleaseTag reports whether tag is safe to embed in a release URL.
func IsValidReleaseTag(tag string) bool {
	return validReleaseTag.MatchString(tag)
}

// UpdateChannel returns the repository and latest release URL for UI display.
func UpdateChannel(tag string) map[string]string {
	repo := UpdateRepo()
	return map[string]string{
		"repo":       repo,
		"repo_url":   "https://github.com/" + repo,
		"release_url": func() string {
			if tag == "" {
				return "https://github.com/" + repo + "/releases/latest"
			}
			return releasePageURL(tag)
		}(),
	}
}

// Keep it in sync with the template from service_sysv_linux.go file
// Use "ps | grep -v grep | grep $(get_pid)" because "ps PID" may not work on OpenWrt
const SysvScript = `#!/bin/sh
# For RedHat and cousins:
# chkconfig: - 99 01
# description: {{.Description}}
# processname: {{.Path}}
### BEGIN INIT INFO
# Provides:          {{.Path}}
# Required-Start:
# Required-Stop:
# Default-Start:     2 3 4 5
# Default-Stop:      0 1 6
# Short-Description: {{.DisplayName}}
# Description:       {{.Description}}
### END INIT INFO
cmd="{{.Path}}{{range .Arguments}} {{.|cmd}}{{end}}"
name=$(basename $(readlink -f $0))
pid_file="/var/run/$name.pid"
stdout_log="/var/log/$name.log"
stderr_log="/var/log/$name.err"
[ -e /etc/sysconfig/$name ] && . /etc/sysconfig/$name
get_pid() {
    cat "$pid_file"
}
is_running() {
    [ -f "$pid_file" ] && ps | grep -v grep | grep $(get_pid) > /dev/null 2>&1
}
case "$1" in
    start)
        if is_running; then
            echo "Already started"
        else
            echo "Starting $name"
            {{if .WorkingDirectory}}cd '{{.WorkingDirectory}}'{{end}}
            $cmd >> "$stdout_log" 2>> "$stderr_log" &
            echo $! > "$pid_file"
            if ! is_running; then
                echo "Unable to start, see $stdout_log and $stderr_log"
                exit 1
            fi
        fi
    ;;
    stop)
        if is_running; then
            echo -n "Stopping $name.."
            kill $(get_pid)
            for i in $(seq 1 10)
            do
                if ! is_running; then
                    break
                fi
                echo -n "."
                sleep 1
            done
            echo
            if is_running; then
                echo "Not stopped; may still be shutting down or shutdown may have failed"
                exit 1
            else
                echo "Stopped"
                if [ -f "$pid_file" ]; then
                    rm "$pid_file"
                fi
            fi
        else
            echo "Not running"
        fi
    ;;
    restart)
        $0 stop
        if is_running; then
            echo "Unable to stop, will not attempt to start"
            exit 1
        fi
        $0 start
    ;;
    status)
        if is_running; then
            echo "Running"
        else
            echo "Stopped"
            exit 1
        fi
    ;;
    *)
    echo "Usage: $0 {start|stop|restart|status}"
    exit 1
    ;;
esac
exit 0
`

const SystemdScript = `[Unit]
Description={{.Description}}
ConditionFileIsExecutable={{.Path|cmdEscape}}
{{range $i, $dep := .Dependencies}} 
{{$dep}} {{end}}
[Service]
LimitNOFILE=65536
StartLimitInterval=5
StartLimitBurst=10
ExecStart={{.Path|cmdEscape}}{{range .Arguments}} {{.|cmd}}{{end}}
{{if .ChRoot}}RootDirectory={{.ChRoot|cmd}}{{end}}
{{if .WorkingDirectory}}WorkingDirectory={{.WorkingDirectory|cmdEscape}}{{end}}
{{if .UserName}}User={{.UserName}}{{end}}
{{if .ReloadSignal}}ExecReload=/bin/kill -{{.ReloadSignal}} "$MAINPID"{{end}}
{{if .PIDFile}}PIDFile={{.PIDFile|cmd}}{{end}}
{{if and .LogOutput .HasOutputFileSupport -}}
StandardOutput=file:/var/log/{{.Name}}.out
StandardError=file:/var/log/{{.Name}}.err
{{- end}}
Restart=always
RestartSec=120
[Install]
WantedBy=multi-user.target
`

// UpdateNps 检查并替换服务端到最新版本。
// 返回 updated=true 表示已用新版本替换当前二进制（调用方应重启服务使其生效）；
// updated=false 且 err=nil 表示当前已是最新版本，未做任何改动。
func UpdateNps() (updated bool, err error) {
	latest, err := fetchLatestVersion()
	if err != nil {
		return false, err
	}
	fmt.Println("最新版本为：", latest)
	if compareVersion(version.VERSION, latest) >= 0 {
		fmt.Println("当前已是最新版本，无需更新")
		return false, nil
	}
	tempDir := filepath.Join(common.GetAppPath(), "temp")
	destPath, err := downloadLatest2("server", tempDir)
	if err != nil {
		return false, err
	}
	if err := copyStaticFileReplaceNps(destPath, common.GetAppPath()); err != nil {
		return false, err
	}
	fmt.Println("更新成功")
	return true, nil
}

func fetchLatestVersion() (string, error) {
	rl, err := fetchReleaseByURL(releaseAPIURL())
	if err != nil {
		return "", err
	}
	return rl.TagName, nil
}

func fetchReleaseByURL(url string) (*release, error) {
	req, err := http.NewRequest(http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", "nps-updater")
	resp, err := metadataClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	b, err := ioutil.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}
	rl := new(release)
	if err := json.Unmarshal(b, rl); err != nil {
		return nil, err
	}
	if rl.TagName == "" {
		return nil, errors.New("无法解析最新版本号")
	}
	return rl, nil
}

// compareVersion 按版本号逐段比较，返回 -1、0、1
func compareVersion(a, b string) int {
	av := parseVersion(a)
	bv := parseVersion(b)
	for i := 0; i < len(av) || i < len(bv); i++ {
		var x, y int
		if i < len(av) {
			x = av[i]
		}
		if i < len(bv) {
			y = bv[i]
		}
		if x < y {
			return -1
		}
		if x > y {
			return 1
		}
	}
	return 0
}

func parseVersion(v string) []int {
	// Extract every numeric component. This accepts both plain versions
	// ("v0.26.41") and release tags with a prefix ("custom-v0.26.41.1").
	nums := make([]int, 0, 4)
	v = strings.TrimSpace(v)
	for i := 0; i < len(v); {
		if v[i] < '0' || v[i] > '9' {
			i++
			continue
		}
		n := 0
		for i < len(v) && v[i] >= '0' && v[i] <= '9' {
			n = n*10 + int(v[i]-'0')
			i++
		}
		nums = append(nums, n)
	}
	if len(nums) == 0 {
		return []int{0}
	}
	return nums
}

// CompareVersion compares two version/tag strings numerically, returning -1, 0 or 1.
func CompareVersion(a, b string) int {
	return compareVersion(a, b)
}

// IsVersionOlder reports whether current is older than latest.
func IsVersionOlder(current, latest string) bool {
	return compareVersion(current, latest) < 0
}

func UpdateNpc() {
	destPath, err := downloadLatest("client")
	if err != nil {
		log.Println("下载更新失败：", err)
		return
	}
	//复制文件到对应目录
	if _, err := copyStaticFile(destPath, "npc"); err != nil {
		log.Println("替换客户端文件失败：", err)
		return
	}
	fmt.Println("Update completed, please restart")
}

// UpdateNpcNew 检查并替换客户端到最新版本。
// 返回 true 表示已用新版本替换当前二进制，调用方可以据此重启已注册的系统服务。
func UpdateNpcNew() bool {
	updated, err := ApplyNpcUpdate("", nil)
	if err != nil {
		log.Println("更新失败：", err)
		return false
	}
	if !updated {
		fmt.Println("当前已是最新版本，无需更新")
	}
	return updated
}

// UpdateProgress reports a client-side update stage to the caller (normally NPS).
type UpdateProgress func(stage, message string)

// ApplyNpcUpdate replaces the NPC executable with targetVersion (or the latest
// release when targetVersion is empty). It returns updated=false when the
// current binary is already at least targetVersion.
func ApplyNpcUpdate(targetVersion string, progress UpdateProgress) (updated bool, err error) {
	if targetVersion == "" {
		targetVersion, err = fetchLatestVersion()
		if err != nil {
			return false, fmt.Errorf("获取最新版本失败: %w", err)
		}
	}
	if !IsValidReleaseTag(targetVersion) {
		return false, fmt.Errorf("版本号格式不合法: %q", targetVersion)
	}
	log.Println("目标版本：", targetVersion)
	if compareVersion(version.VERSION, targetVersion) >= 0 {
		return false, nil
	}
	notify := func(stage, message string) {
		if progress != nil {
			progress(stage, message)
		}
	}

	notify("downloading", "正在下载 "+targetVersion)
	base := common.GetTmpPath()
	if err = os.MkdirAll(base, 0755); err != nil {
		return false, fmt.Errorf("创建临时目录失败: %w", err)
	}
	tempDir, err := os.MkdirTemp(base, "npc-update-*")
	if err != nil {
		return false, fmt.Errorf("创建更新临时目录失败: %w", err)
	}
	defer os.RemoveAll(tempDir)

	destPath, err := downloadVersionAndUnpack("client", tempDir, targetVersion)
	if err != nil {
		return false, fmt.Errorf("下载更新失败: %w", err)
	}
	notify("installing", "下载完成，正在替换 NPC 程序")
	if err = copyStaticFileReplaceNpc(destPath, common.GetAppPath()); err != nil {
		return false, fmt.Errorf("替换客户端文件失败: %w", err)
	}
	return true, nil
}

type release struct {
	TagName     string `json:"tag_name"`
	Name        string `json:"name"`
	HTMLURL     string `json:"html_url"`
	Body        string `json:"body"`
	PublishedAt string `json:"published_at"`
	Draft       bool   `json:"draft"`
	Prerelease  bool   `json:"prerelease"`
	Assets      []struct {
		ID                 int64  `json:"id"`
		Name               string `json:"name"`
		URL                string `json:"url"`
		BrowserDownloadURL string `json:"browser_download_url"`
	} `json:"assets"`
}

func downloadLatest(bin string) (string, error) {
	return downloadAndUnpack(bin, "")
}

func downloadLatest2(bin string, path string) (string, error) {
	return downloadAndUnpack(bin, path)
}

// downloadAndUnpack fetches the latest release package for the current OS/arch.
// Releases ship as .tar.gz (see build.assets.sh / release.yml).
func downloadAndUnpack(bin, unpackPath string) (string, error) {
	ver, err := fetchLatestVersion()
	if err != nil {
		return "", fmt.Errorf("获取版本信息失败: %w", err)
	}
	return downloadVersionAndUnpack(bin, unpackPath, ver)
}

func downloadVersionAndUnpack(bin, unpackPath, ver string) (string, error) {
	if !IsValidReleaseTag(ver) {
		return "", fmt.Errorf("版本号格式不合法: %q", ver)
	}
	fmt.Println("the latest version is", ver)
	filename := runtime.GOOS + "_" + runtime.GOARCH + "_" + bin + ".tar.gz"
	downloadUrl := releaseDownloadURL(ver, filename)
	useAssetAPI := false
	// The API asset endpoint redirects to GitHub's object storage. It is much
	// faster and more reliable from some networks than github.com/releases/download.
	if rl, err := fetchReleaseByURL("https://api.github.com/repos/" + UpdateRepo() + "/releases/tags/" + ver); err == nil {
		for _, a := range rl.Assets {
			if a.Name == filename && a.URL != "" {
				downloadUrl = a.URL
				useAssetAPI = true
				break
			}
		}
	}
	fmt.Println("download package from ", downloadUrl)
	req, err := http.NewRequest(http.MethodGet, downloadUrl, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", "nps-updater")
	if useAssetAPI {
		req.Header.Set("Accept", "application/octet-stream")
	}
	resp, err := releaseDownloadClient.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("下载失败: HTTP %d %s", resp.StatusCode, downloadUrl)
	}
	reader := newProgressReader(resp.Body, resp.ContentLength)
	destPath, err := unpackit.Unpack(reader, unpackPath)
	reader.finish()
	if err != nil {
		return "", err
	}
	if bin == "server" {
		destPath = strings.Replace(destPath, "/web", "", -1)
		destPath = strings.Replace(destPath, `\web`, "", -1)
		destPath = strings.Replace(destPath, "/views", "", -1)
		destPath = strings.Replace(destPath, `\views`, "", -1)
	} else {
		destPath = strings.Replace(destPath, `\conf`, "", -1)
		destPath = strings.Replace(destPath, "/conf", "", -1)
	}
	return destPath, nil
}

func copyStaticFile(srcPath, bin string) (string, error) {
	// nps web UI is embedded in the binary; no web/ files to copy.
	binPath, _ := filepath.Abs(os.Args[0])
	srcBin := filepath.Join(srcPath, bin)
	if common.IsWindows() {
		srcBin += ".exe"
	}
	if _, err := os.Stat(srcBin); err != nil {
		return "", fmt.Errorf("更新包中未找到可执行文件 %s: %w", srcBin, err)
	}
	if !common.IsWindows() {
		if _, err := copyFile(srcBin, "/usr/bin/"+bin); err != nil {
			if _, err := copyFile(srcBin, "/usr/local/bin/"+bin); err != nil {
				return "", err
			}
			binPath = "/usr/local/bin/" + bin
		} else {
			binPath = "/usr/bin/" + bin
		}
	} else {
		destBin := filepath.Join(common.GetAppPath(), bin+".exe")
		if err := replaceExecutable(srcBin, destBin); err != nil {
			return "", err
		}
		binPath = destBin
	}
	chMod(binPath, 0755)
	return binPath, nil
}

func copyStaticFileReplaceNps(srcPath, descPath string) error {
	// Web UI is embedded in the binary; only replace the executable.
	return replaceBinFromPackage(srcPath, descPath, "nps")
}

func copyStaticFileReplaceNpc(srcPath, descPath string) error {
	return replaceBinFromPackage(srcPath, descPath, "npc")
}

func replaceBinFromPackage(srcPath, descPath, bin string) error {
	srcBin := filepath.Join(srcPath, bin)
	destBin := filepath.Join(descPath, bin)
	if common.IsWindows() {
		srcBin += ".exe"
		destBin += ".exe"
	}
	// Prefer replacing the actually running binary when its basename matches.
	if exe, err := os.Executable(); err == nil {
		if filepath.Base(exe) == filepath.Base(destBin) {
			destBin = exe
		}
	}
	if _, err := os.Stat(srcBin); err != nil {
		// unpackit may return a nested root dir; search one level if needed
		if found, findErr := findBinInDir(srcPath, filepath.Base(srcBin)); findErr == nil {
			srcBin = found
		} else {
			return fmt.Errorf("更新包中未找到可执行文件 %s: %w", srcBin, err)
		}
	}
	if err := replaceExecutable(srcBin, destBin); err != nil {
		return err
	}
	chMod(destBin, 0755)
	// Clean temp package; keep parent temp dir if still in use
	_ = os.RemoveAll(srcPath)
	return nil
}

func findBinInDir(root, name string) (string, error) {
	var found string
	err := filepath.Walk(root, func(path string, info os.FileInfo, err error) error {
		if err != nil || info == nil || info.IsDir() {
			return err
		}
		if info.Name() == name {
			found = path
			return errors.New("found")
		}
		return nil
	})
	if found != "" {
		return found, nil
	}
	if err != nil {
		return "", err
	}
	return "", os.ErrNotExist
}

// replaceExecutable places srcBin at destBin. On Windows a running executable
// cannot be overwritten, but it can be renamed aside first.
func replaceExecutable(srcBin, destBin string) error {
	if _, err := os.Stat(srcBin); err != nil {
		return fmt.Errorf("源文件不存在: %s: %w", srcBin, err)
	}
	if dstFi, err := os.Stat(destBin); err == nil {
		if srcFi, err := os.Stat(srcBin); err == nil {
			if os.SameFile(srcFi, dstFi) {
				return nil
			}
		}
	}
	if err := os.MkdirAll(filepath.Dir(destBin), 0755); err != nil {
		return err
	}

	// Move the current binary out of the way when present (required on Windows
	// while the process is still running).
	if _, err := os.Stat(destBin); err == nil {
		bak := destBin + ".old"
		_ = os.Remove(bak)
		if err := os.Rename(destBin, bak); err != nil {
			return fmt.Errorf("无法备份当前程序 %s: %w", destBin, err)
		}
	}

	// Same filesystem: rename is atomic. Fall back to copy across volumes.
	if err := os.Rename(srcBin, destBin); err != nil {
		if _, copyErr := copyFile(srcBin, destBin); copyErr != nil {
			// Best-effort restore of previous binary
			bak := destBin + ".old"
			if _, statErr := os.Stat(bak); statErr == nil {
				_ = os.Rename(bak, destBin)
			}
			return fmt.Errorf("替换可执行文件失败: %w", copyErr)
		}
		_ = os.Remove(srcBin)
	}
	return nil
}

func InstallNpc() {
	path := common.GetInstallPath()
	if !common.FileExists(path) {
		err := os.Mkdir(path, 0755)
		if err != nil {
			log.Fatal(err)
		}
	}
	if _, err := copyStaticFile(common.GetAppPath(), "npc"); err != nil {
		log.Fatalln(err)
	}
}

func InstallNps() string {
	path := common.GetInstallPath()
	log.Println("install path:" + path)
	if !common.FileExists(path) {
		MkidrDirAll(path, "conf")
		// not copy config if the config file is exist
		if err := CopyDir(filepath.Join(common.GetAppPath(), "conf"), filepath.Join(path, "conf")); err != nil {
			log.Fatalln(err)
		}
		chMod(filepath.Join(path, "conf"), 0766)
	}
	binPath, err := copyStaticFile(common.GetAppPath(), "nps")
	if err != nil {
		log.Fatalln(err)
	}
	log.Println("install ok!")
	log.Println("Web UI is embedded in the nps binary; no web/ directory is required")
	log.Println("The new configuration file is located in", path, "you can edit them")
	if !common.IsWindows() {
		log.Println(`You can start with:
nps start|stop|restart|uninstall|update
anywhere!`)
	} else {
		log.Println(`You can copy executable files to any directory and start working with:
nps.exe start|stop|restart|uninstall|update
now!`)
	}
	chMod(common.GetLogPath(), 0777)
	return binPath
}

func InstallNpsToCurrentDir() string {
	path := common.GetAppPath()
	log.Println("install path:" + path)
	log.Println("install ok!")
	chMod(filepath.Join(path, "nps.log"), 0777)

	if !common.IsWindows() {
		path = filepath.Join(path, "nps")
	} else {
		path = filepath.Join(path, "nps.exe")
	}
	return path
}

func MkidrDirAll(path string, v ...string) {
	for _, item := range v {
		if err := os.MkdirAll(filepath.Join(path, item), 0755); err != nil {
			log.Fatalf("Failed to create directory %s error:%s", path, err.Error())
		}
	}
}

func CopyDir(srcPath string, destPath string) error {
	//检测目录正确性
	if srcInfo, err := os.Stat(srcPath); err != nil {
		fmt.Println(err.Error())
		return err
	} else {
		if !srcInfo.IsDir() {
			e := errors.New("SrcPath is not the right directory!")
			return e
		}
	}
	if destInfo, err := os.Stat(destPath); err != nil {
		return err
	} else {
		if !destInfo.IsDir() {
			e := errors.New("DestInfo is not the right directory!")
			return e
		}
	}
	err := filepath.Walk(srcPath, func(path string, f os.FileInfo, err error) error {
		if f == nil {
			return err
		}
		if !f.IsDir() {
			destNewPath := strings.Replace(path, srcPath, destPath, -1)
			log.Println("copy file ::" + path + " to " + destNewPath)
			copyFile(path, destNewPath)
			if !common.IsWindows() {
				chMod(destNewPath, 0766)
			}
		}
		return nil
	})
	return err
}

// 生成目录并拷贝文件
func copyFile(src, dest string) (w int64, err error) {
	srcFile, err := os.Open(src)
	if err != nil {
		return
	}
	defer srcFile.Close()
	//分割path目录
	destSplitPathDirs := strings.Split(dest, string(filepath.Separator))

	//检测时候存在目录
	destSplitPath := ""
	for index, dir := range destSplitPathDirs {
		if index < len(destSplitPathDirs)-1 {
			destSplitPath = destSplitPath + dir + string(filepath.Separator)
			b, _ := pathExists(destSplitPath)
			if b == false {
				log.Println("mkdir:" + destSplitPath)
				//创建目录
				err := os.Mkdir(destSplitPath, os.ModePerm)
				if err != nil {
					log.Fatalln(err)
				}
			}
		}
	}
	dstFile, err := os.Create(dest)
	if err != nil {
		return
	}
	defer dstFile.Close()

	return io.Copy(dstFile, srcFile)
}

// 检测文件夹路径时候存在
func pathExists(path string) (bool, error) {
	_, err := os.Stat(path)
	if err == nil {
		return true, nil
	}
	if os.IsNotExist(err) {
		return false, nil
	}
	return false, err
}

func chMod(name string, mode os.FileMode) {
	if !common.IsWindows() {
		os.Chmod(name, mode)
	}
}
