# websocket 控制面模板（预留）

这里放 websocket 协议的后门源码模板树，结构与 ../http/ 一致：

  websocket/
    Linux/        独立 module，自带 vendor
    Windows/      独立 module，自带 vendor
    ShellCode/    C stager 源码与 Linux/Windows shellcode 模板

当前尚未提供。补齐模板树之外，还需要在 internal/endpoint/transport 里实现
同名协议（实现 Handler 接口并 Register），端点的 --protocol=websocket 才能跑起来。
