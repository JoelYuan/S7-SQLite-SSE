// main.go
package main

import (
	"fmt"
	"log"
	"net"
	"os"
	"os/signal"
	"syscall"
	"time"

	"s7_data_service/internal/cache"
	"s7_data_service/internal/config"
	"s7_data_service/internal/db"
	"s7_data_service/internal/plc"
	"s7_data_service/internal/sse"

	"github.com/gin-gonic/gin"
)

var (
	cfg         *config.Config
	plcManager  *plc.Manager
	dataCache   *cache.Cache
	storage     *db.Storage
	broadcaster *sse.Broadcaster
)

func main() {
	log.SetFlags(log.LstdFlags | log.Lshortfile)

	// 1. 加载配置
	var err error
	cfg, err = config.LoadConfig("config.yaml", "variable_map.xlsx")
	if err != nil {
		log.Fatal("加载配置失败: ", err)
	}

	// 2. 初始化数据库
	storage, err = db.NewStorage("./data.db")
	if err != nil {
		log.Fatal("数据库初始化失败: ", err)
	}

	// 3. 初始化 PLC 管理器
	plcManager = plc.NewManager(cfg.PLCs, toAreaConfigs(cfg.Areas))

	// 4. 初始化缓存解析器
	dataCache, err = cache.NewCache(cfg.Areas, cfg.Tags, plcManager)
	if err != nil {
		log.Fatal("缓存初始化失败: ", err)
	}

	// 5. SSE 广播器
	broadcaster = sse.NewBroadcaster()
	go broadcaster.Start()

	// 6. 启动 Web 服务（含静态页面 + API）
	go startWebServer()

	// 7. 主采集循环
	go pollLoop()

	// 8. 优雅退出
	quit := make(chan os.Signal, 1)
	signal.Notify(quit, syscall.SIGINT, syscall.SIGTERM)
	<-quit
	log.Println("正在关闭服务...")
	storage.Close()
	plcManager.CloseAll()
}

func pollLoop() {
	interval := time.Duration(cfg.IntervalMS) * time.Millisecond
	ticker := time.NewTicker(interval)
	defer ticker.Stop()

	for range ticker.C {
		if err := dataCache.PollRawData(); err != nil {
			log.Printf("采集失败(不影响运行): %v", err)
		}

		changes, current := dataCache.ParseAndDetectChanges()

		if len(changes) > 0 {
			storage.StoreChanges(changes, time.Now())
		}

		// 每秒推送一次完整最新数据（含 ts）
		payload := map[string]interface{}{
			"ts": time.Now().UnixMilli(),
		}
		for k, v := range current {
			payload[k] = v
		}
		broadcaster.Broadcast(payload)
	}
}

// 获取本机IP地址
func getLocalIP() string {
	addrs, err := net.InterfaceAddrs()
	if err != nil {
		return "localhost"
	}

	// 遍历所有地址，找到第一个非APIPA、非回环的IPv4地址
	for _, addr := range addrs {
		if ipnet, ok := addr.(*net.IPNet); ok && !ipnet.IP.IsLoopback() {
			if ipv4 := ipnet.IP.To4(); ipv4 != nil {
				// 排除APIPA地址（169.254.x.x）
				if ipv4[0] != 169 || ipv4[1] != 254 {
					return ipv4.String()
				}
			}
		}
	}

	return "localhost"
}

// 获取本机所有IP地址
func getLocalIPs() []string {
	addrs, err := net.InterfaceAddrs()
	if err != nil {
		return []string{"localhost"}
	}

	var ips []string
	// 遍历所有地址，收集所有非APIPA、非回环的IPv4地址
	for _, addr := range addrs {
		if ipnet, ok := addr.(*net.IPNet); ok && !ipnet.IP.IsLoopback() {
			if ipv4 := ipnet.IP.To4(); ipv4 != nil {
				// 排除APIPA地址（169.254.x.x）
				if ipv4[0] != 169 || ipv4[1] != 254 {
					ips = append(ips, ipv4.String())
				}
			}
		}
	}

	if len(ips) == 0 {
		return []string{"localhost"}
	}

	return ips
}

func startWebServer() {
	gin.SetMode(gin.ReleaseMode)
	r := gin.New()
	r.Use(gin.Recovery())

	r.Static("/web", "./web")
	r.GET("/", func(c *gin.Context) { c.Redirect(302, "/web") })
	r.GET("/events", broadcaster.Handler())

	r.GET("/api/history", func(c *gin.Context) {
		name := c.Query("name")
		startStr := c.Query("start")
		endStr := c.Query("end")

		startTime, err := time.Parse(time.RFC3339, startStr)
		if err != nil {
			c.JSON(400, gin.H{"error": "无效的开始时间格式，应为 RFC3339 格式"})
			return
		}

		endTime, err := time.Parse(time.RFC3339, endStr)
		if err != nil {
			c.JSON(400, gin.H{"error": "无效的结束时间格式，应为 RFC3339 格式"})
			return
		}

		data, err := storage.QueryHistory(name, startTime, endTime)
		if err != nil {
			c.JSON(500, gin.H{"error": err.Error()})
			return
		}
		c.JSON(200, data)
	})

	// 导出数据API
	r.GET("/api/export", func(c *gin.Context) {
		name := c.Query("name")
		startStr := c.Query("start")
		endStr := c.Query("end")
		format := c.DefaultQuery("format", "csv")

		if name == "" {
			c.JSON(400, gin.H{"error": "变量名不能为空"})
			return
		}

		startTime, err := time.Parse(time.RFC3339, startStr)
		if err != nil {
			c.JSON(400, gin.H{"error": "无效的开始时间格式，应为 RFC3339 格式"})
			return
		}

		endTime, err := time.Parse(time.RFC3339, endStr)
		if err != nil {
			c.JSON(400, gin.H{"error": "无效的结束时间格式，应为 RFC3339 格式"})
			return
		}

		// 生成唯一文件名
		fileName := fmt.Sprintf("%s_%s_%s.%s",
			name,
			startTime.Format("20060102_150405"),
			endTime.Format("20060102_150405"),
			format)
		filePath := fmt.Sprintf("./exports/%s", fileName)

		// 确保exports目录存在
		os.MkdirAll("./exports", 0755)

		// 执行导出
		var exportErr error
		if format == "excel" {
			exportErr = storage.ExportToExcel(name, startTime, endTime, filePath)
		} else {
			exportErr = storage.ExportToCSV(name, startTime, endTime, filePath)
		}

		if exportErr != nil {
			c.JSON(500, gin.H{"error": fmt.Sprintf("导出失败: %v", exportErr)})
			return
		}

		// 设置响应头，让浏览器下载文件
		c.Header("Content-Description", "File Transfer")
		c.Header("Content-Disposition", fmt.Sprintf("attachment; filename=%s", fileName))
		if format == "excel" {
			c.Header("Content-Type", "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet")
		} else {
			c.Header("Content-Type", "text/csv")
		}
		c.File(filePath)
	})

	localIP := getLocalIP()
	allIPs := getLocalIPs()
	log.Printf("Web服务启动 → 本地访问: http://localhost%s", cfg.HTTPPort)

	// 显示所有可用的外部设备访问地址
	if len(allIPs) > 0 {
		log.Printf("外部设备访问地址列表：")
		for _, ip := range allIPs {
			log.Printf("  - http://%s%s", ip, cfg.HTTPPort)
			log.Printf("    SSE端点: http://%s%s/events", ip, cfg.HTTPPort)
		}
	} else {
		log.Printf("外部设备访问: http://%s%s", localIP, cfg.HTTPPort)
		log.Printf("SSE端点: http://%s%s/events", localIP, cfg.HTTPPort)
	}

	log.Printf("强制监听所有网卡: 0.0.0.0:8080")
	log.Fatal(r.Run("0.0.0.0:8080"))
}

func toAreaConfigs(areas []config.Area) []plc.AreaConfig {
	var ret []plc.AreaConfig
	for _, a := range areas {
		ret = append(ret, plc.AreaConfig{
			Name:     a.Name,
			PLC:      a.PLC,
			DBNumber: a.DB,
			Start:    a.Start,
			Size:     a.Size,
		})
	}
	return ret
}
