package main

import (
	"context"
	"flag"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/gin-gonic/gin"
	"go.uber.org/zap"

	"cuotiben/internal/ai"
	"cuotiben/internal/api"
	"cuotiben/internal/config"
	"cuotiben/internal/kg"
	"cuotiben/internal/logx"
	"cuotiben/internal/platform"
	"cuotiben/internal/queue"
	"cuotiben/internal/service"
	"cuotiben/internal/store"
)

func main() {
	fs := flag.NewFlagSet("cuotiben", flag.ExitOnError)
	var (
		port     = fs.Int("port", 0, "监听端口，0 表示从 18080 自动选取")
		open     = fs.Bool("open", false, "启动后自动打开浏览器")
		debug    = fs.Bool("debug", false, "调试模式（更详细日志）")
		showV    = fs.Bool("version", false, "打印版本号")
		cfgPath  = fs.String("config", "", "配置文件路径（默认 数据目录/config.yaml）")
		childFlg = fs.Bool("child", false, "子进程模式：stdin 保活（父进程退出即退出），stdout 输出 CUOTIBEN_READY 就绪行")
	)
	args := os.Args[1:]

	// 支持子命令风格：cuotiben serve [flags]；也兼容直接 cuotiben [flags]
	if len(args) > 0 && args[0] == "serve" {
		args = args[1:]
	}
	if err := fs.Parse(args); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	if fs.NArg() > 0 {
		fmt.Fprintf(os.Stderr, "未知参数: %v（提示: 用 cuotiben serve --port 18080 --open）\n", fs.Args())
		os.Exit(2)
	}

	if *showV {
		fmt.Printf("cuotiben %s %s/%s\n", config.Version, runtime.GOOS, runtime.GOARCH)
		return
	}

	// 配置文件路径：-config 指定，默认数据目录 config.yaml
	cfgFile := *cfgPath
	if cfgFile == "" {
		if p, err := config.DefaultConfigPath(); err == nil {
			cfgFile = p
		}
	}
	if created, err := config.EnsureFileConfig(cfgFile); err != nil {
		fmt.Fprintf(os.Stderr, "init config file: %v\n", err)
		os.Exit(1)
	} else if created {
		fmt.Fprintf(os.Stderr, "已生成配置文件: %s\n", cfgFile)
	}
	fileCfg, err := config.LoadFileConfig(cfgFile)
	if err != nil {
		fmt.Fprintf(os.Stderr, "load config: %v\n", err)
		os.Exit(1)
	}
	if *port == 0 {
		*port = fileCfg.Server.Port
	}
	if !*debug {
		*debug = fileCfg.Server.Debug
	}

	logger, err := logx.New(*debug)
	if err != nil {
		fmt.Fprintf(os.Stderr, "init logger: %v\n", err)
		os.Exit(1)
	}
	defer logger.Sync()

	cfg := config.Default()
	cfg.Port = *port
	cfg.Open = *open
	cfg.Debug = *debug

	dataDir, err := platform.DataDir()
	if err != nil {
		logger.Fatal("resolve data dir", zap.Error(err))
	}
	cfg.DataDir = dataDir
	logger.Info("应用启动",
		zap.String("version", config.Version),
		zap.String("os", cfg.OS),
		zap.String("arch", cfg.Arch),
		zap.String("data_dir", dataDir),
		zap.String("config_file", cfgFile),
	)

	// 单实例锁：子进程模式跳过（桌面壳已负责单实例）；
	// 若已有实例运行，则打开浏览器到已运行端口后退出
	if !*childFlg {
		if pid, port := readLock(); port > 0 && isRunning(pid) {
			logger.Info("检测到已运行实例", zap.Int("port", port))
			if *open {
				openBrowser(fmt.Sprintf("http://127.0.0.1:%d", port))
			}
			fmt.Fprintf(os.Stderr, "已有实例运行在端口 %d，退出当前进程。\n", port)
			return
		}
	}

	// 数据库
	dbPath, err := platform.DBPath()
	if err != nil {
		logger.Fatal("resolve db path", zap.Error(err))
	}
	db, err := store.Open(dbPath)
	if err != nil {
		logger.Fatal("open db", zap.Error(err))
	}
	defer db.Close()
	if err := store.Migrate(db); err != nil {
		logger.Fatal("migrate db", zap.Error(err))
	}
	logger.Info("数据库就绪", zap.String("path", dbPath))

	// 知识图谱：内置数据自动导入（幂等）→ 内存引擎加载
	importer := kg.NewImporter(db)
	if results, err := importer.EnsureImported(context.Background()); err != nil {
		logger.Warn("内置图谱导入失败", zap.Error(err))
	} else {
		for _, res := range results {
			logger.Info("内置图谱导入",
				zap.String("subject", res.Subject),
				zap.Int("topics", res.TopicCount),
				zap.Int("edges", res.EdgeCount),
				zap.Int("questions", res.QuestionCount),
				zap.Int("migrated", res.Migrated),
				zap.Bool("skipped", res.Skipped),
			)
		}
	}
	kgEngine := kg.NewEngine(db)
	if err := kgEngine.Load(context.Background()); err != nil {
		logger.Warn("图谱引擎加载失败", zap.Error(err))
	} else {
		logger.Info("图谱引擎就绪", zap.Int("topics", kgEngine.Count()))
	}
	kgSvc := kg.NewService(db, kgEngine)

	// 注入知识点名称解析（service 层通过包级函数解耦 kg 依赖）
	service.TopicNameByID = func(topicID string) (string, bool) {
		if t, ok := kgEngine.Get(topicID); ok {
			return t.Name, true
		}
		return "", false
	}
	service.TopicIDByName = func(name string) string {
		return kgEngine.ResolveName(name)
	}
	service.ResolveTopicsBest = func(names []string, subject string) []string {
		return kgEngine.ResolveNamesBest(names, subject)
	}
	service.InferGradeByTopics = func(names []string, subject string) (int, bool) {
		return kgEngine.InferGrade(names, subject)
	}

	// 清理超过 24h 的临时上传文件
	platform.CleanupUploads(24 * time.Hour)

	// AI Provider 管理器（配置唯一持久层 config.yaml；启动时自动迁移 DB 旧配置）
	aiMgr := ai.NewManager(cfgFile, db)

	// 异步任务队列（AI 提取/诊断/生成并发 2）
	q := queue.New(2, logger)
	q.Register(ai.TaskExtract, service.NewExtractHandler(aiMgr, db, logger))
	q.Register(ai.TaskDiagnose, service.NewDiagnoseHandler(aiMgr, db, kgSvc, logger))
	q.Register(ai.TaskGenerate, service.NewGenerateHandler(aiMgr, db, kgSvc, logger))
	q.Start()
	defer q.Stop()

	// 选取端口
	listenPort, listener, err := pickPort(*port)
	if err != nil {
		logger.Fatal("pick port", zap.Error(err))
	}
	logger.Info("监听端口", zap.Int("port", listenPort))

	// 写单实例锁（子进程模式跳过，由桌面壳负责单实例）
	if !*childFlg {
		writeLock(os.Getpid(), listenPort)
		defer os.Remove(lockPath())
	}

	// HTTP 服务
	if !*debug {
		gin.SetMode(gin.ReleaseMode)
	}
	r := gin.New()
	r.Use(gin.Recovery())
	if *debug {
		r.Use(gin.Logger())
	}
	api.RegisterHealth(r, db != nil, aiMgr, kgEngine)
	api.RegisterQuestions(r, db, q, kgSvc)
	api.RegisterTasks(r, q)
	api.RegisterAIConfig(r, aiMgr)
	api.RegisterIMA(r, db, cfgFile)
	api.RegisterUsage(r, db)
	api.RegisterImages(r)
	api.RegisterKG(r, kgSvc, importer)
	api.RegisterTraining(r, db, q)
	api.RegisterReview(r, db)
	api.RegisterPaper(r, db)
	api.RegisterDiagnose(r, db, kgSvc, aiMgr, logger)
	api.RegisterTeacher(r, db, kgSvc, aiMgr, logger)
	api.RegisterFrontend(r)

	srv := &http.Server{Handler: r}
	go func() {
		if err := srv.Serve(listener); err != nil && err != http.ErrServerClosed {
			logger.Fatal("serve", zap.Error(err))
		}
	}()

	url := fmt.Sprintf("http://127.0.0.1:%d", listenPort)
	logger.Info("服务已启动", zap.String("url", url))
	if *childFlg {
		// 桌面壳协议行：stdout 解析此行后加载窗口
		fmt.Printf("CUOTIBEN_READY %s\n", url)
	} else {
		fmt.Println(url)
	}
	if *open {
		openBrowser(url)
	}

	// 优雅退出：SIGINT/SIGTERM；子进程模式额外监听 stdin（父进程退出即退出，防孤儿）
	quit := make(chan os.Signal, 1)
	signal.Notify(quit, syscall.SIGINT, syscall.SIGTERM)
	if *childFlg {
		go func() {
			buf := make([]byte, 1)
			for {
				if _, err := os.Stdin.Read(buf); err != nil {
					logger.Info("检测到父进程退出（stdin 关闭），自动退出")
					quit <- syscall.SIGTERM
					return
				}
			}
		}()
	}
	<-quit
	logger.Info("收到退出信号，正在关闭")
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_ = srv.Shutdown(ctx)
	logger.Info("已退出")
}

// pickPort 选取可用端口：指定端口优先，否则从 18080 递增查找。
func pickPort(prefer int) (int, net.Listener, error) {
	if prefer > 0 {
		ln, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", prefer))
		if err != nil {
			return 0, nil, fmt.Errorf("listen :%d: %w", prefer, err)
		}
		return prefer, ln, nil
	}
	for p := 18080; p < 18180; p++ {
		ln, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", p))
		if err == nil {
			return p, ln, nil
		}
	}
	return 0, nil, fmt.Errorf("no available port in 18080-18179")
}

func lockPath() string {
	dir, err := platform.DataDir()
	if err != nil {
		return ""
	}
	return dir + "/port.lock"
}

// readLock 读取锁文件，返回 (pid, port)。
func readLock() (int, int) {
	p := lockPath()
	if p == "" {
		return 0, 0
	}
	b, err := os.ReadFile(p)
	if err != nil {
		return 0, 0
	}
	parts := strings.Split(strings.TrimSpace(string(b)), ":")
	if len(parts) != 2 {
		return 0, 0
	}
	pid, _ := strconv.Atoi(parts[0])
	port, _ := strconv.Atoi(parts[1])
	return pid, port
}

func writeLock(pid, port int) {
	p := lockPath()
	if p == "" {
		return
	}
	_ = os.WriteFile(p, []byte(fmt.Sprintf("%d:%d", pid, port)), 0o644)
}

// isRunning 判断指定 pid 进程是否存活。
func isRunning(pid int) bool {
	if pid <= 0 {
		return false
	}
	proc, err := os.FindProcess(pid)
	if err != nil {
		return false
	}
	return proc.Signal(syscall.Signal(0)) == nil
}

// openBrowser 跨平台打开默认浏览器。
func openBrowser(url string) {
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "darwin":
		cmd = exec.Command("open", url)
	case "windows":
		cmd = exec.Command("rundll32", "url.dll,FileProtocolHandler", url)
	default:
		cmd = exec.Command("xdg-open", url)
	}
	_ = cmd.Start()
}
