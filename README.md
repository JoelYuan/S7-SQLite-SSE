# S7-SQLite-SSE
能够通用化处理西门子PLC的数据长期保存到数据库的应用，win复制exe和配置位号点表，即可用


只要下载zip即可，里面就是完整的源代码

> go run .
> 
2025/12/09 18:58:16 main.go:245: Web服务启动 → 本地访问: http://localhost:8080

2025/12/09 18:58:16 main.go:249: 外部设备访问地址列表：

2025/12/09 18:58:16 main.go:251:   - http://192.168.1.121:8080

2025/12/09 18:58:16 main.go:252:     SSE端点: http://192.168.1.121:8080/events

2025/12/09 18:58:16 main.go:251:   - http://192.168.3.32:8080

2025/12/09 18:58:16 main.go:252:     SSE端点: http://192.168.3.32:8080/events

2025/12/09 18:58:16 main.go:259: 强制监听所有网卡: 0.0.0.0:8080

2025/12/09 18:58:28 broadcaster.go:86: SSE客户端连接 → 客户端IP: 192.168.1.121, 当前连接数: 1

2025/12/09 18:59:36 broadcaster.go:94: SSE客户端断开 → 客户端IP: 192.168.1.121, 当前连接数: 0

<img width="2880" height="1466" alt="image" src="https://github.com/user-attachments/assets/49c5c1a7-c55c-4bda-9db2-3823cba6e0a6" />


能够看到web网关，可以查看历史曲线和导出数据到csv（数据库data.db）


项目也可以不编译，直接保留以下几个文件，点击exe启动是一样的

│   ├── config.yaml          //我们要读的PLC的内容，可以分为几个IP的多个区域

│   ├── variable_map.xlsx    //我们要的信号点表，它们对应某个唯一区域名称的偏移量和类型

│   ├── s7_data_service.exe

web/

│   ├── index.html
