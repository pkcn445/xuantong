/*
 * xuantong_beacon.h —— 玄同 BOF 插件的 Beacon API 声明
 *
 * 用法：在 BOF 源码里包含本文件即可，不必再手写 __declspec(dllimport) 声明。
 *
 *   #include "xuantong_beacon.h"
 *
 * 编译（不链接，产物为 COFF 对象）：
 *   x86_64-w64-mingw32-gcc -c -O2 \
 *     -fno-stack-protector \
 *     -fno-asynchronous-unwind-tables -fno-unwind-tables \
 *     -mno-stack-arg-probe main.c -o main.o
 *
 * 本头文件声明的 API 集合与后门加载器实际提供的集合一一对应，
 * 由平台的一致性测试守护（加载器增减 API 时本文件必须同步）。
 *
 * ------------------------------------------------------------------
 * BOF 入口（不是 Beacon API，但同样是硬约定）
 * ------------------------------------------------------------------
 * 入口符号缺省为 go，可由插件 config.json 的 entry 改名；加载器按
 *
 *   void go(char *args, int len);
 *
 * 调用：args 指向 master 按 bof_pack 规则打包后的原始字节，len 是它的字节
 * 数（空参数时 args 为 0、len 为 0）。入口必须按 C 调用约定正常返回；异步
 * 输出用的回调必须在入口返回前注册。完整说明见 SDK 规范
 * spec/plugin-development.md §3 与 §7。
 *
 * 除 Beacon API 外，BOF 还可以直接引用系统 DLL 导出（kernel32、ntdll、
 * msvcrt 等）与少量加载器补齐的 CRT 符号；也支持 CS 生态约定的
 * 「模块$导出」限定写法（如 KERNEL32$CreateFileA、WS2_32$socket——
 * 模块名自动补 .dll，按模块精确解析，不回落裸名搜索）。搜索顺序、DLL 清单
 * 与 CRT 别名见 spec/plugin-development.md §7.2。表外 DLL 的导入会在
 * 加载期失败。
 *
 * ------------------------------------------------------------------
 * 与 Cobalt Strike beacon.h 的差异（务必先读）
 * ------------------------------------------------------------------
 * 玄同加载器按自己的约定实现下列函数，与 CS 的同名函数在参数或返回值上
 * 有差异。参数不同的（如 Inject 系列、Values、toWideChar）照 CS 写法调用会
 * 产生错误结果；仅返回值不同的，CS 写法（忽略返回值）仍兼容。请按本表调用：
 *
 *   BeaconGetSpawnTo
 *     CS: void (BOOL x86, char *buffer, int length)
 *     本: BOOL (int is32, char *buffer, int length)
 *     参数形态相同（is32 非 0 取 32 位路径，0 取 64 位）；本额外返回
 *     TRUE/FALSE。把 spawn 路径写进调用方给的缓冲区（按 length 截断并补
 *     NUL）。玄同没有 spawnto 配置入口：路径固定为系统 rundll32.exe（x64 为
 *     C:\Windows\System32\rundll32.exe，x86 为 C:\Windows\SysWOW64\
 *     rundll32.exe）。需要其它宿主进程的 BOF 必须自行创建。
 *
 *   BeaconSpawnTemporaryProcess
 *     CS: BOOL (BOOL x86, BOOL ignoreToken, STARTUPINFO *si, PROCESS_INFORMATION *pInfo)
 *     本: BOOL (int is32, int reserved, STARTUPINFO *startupInfo, PROCESS_INFORMATION *pProc)
 *     第 3 个参数是 STARTUPINFO 指针（与 CS 相同），传 NULL 由加载器自建；
 *     不是 spawn 路径字符串。第 2 个参数被加载器忽略（令牌冒充降级为
 *     CreateProcessA，STARTUPINFO 里的字符串按 ANSI 解释）。spawn 路径与
 *     BeaconGetSpawnTo 相同（固定 rundll32.exe）。
 *
 *   BeaconInjectProcess
 *     CS: void (HANDLE hProc, int pid, char *payload, int p_len, int p_offset,
 *               char *arg, int a_len)
 *     本: BOOL (HANDLE hProcess, int pid, char *pPayload, int pLength,
 *               char *pCtx, int pCtxLength)
 *     CS 的末两个参数是偏移与长度；本改为上下文指针与它的长度（不是偏移量）。
 *
 *   BeaconInjectTemporaryProcess
 *     CS: void (PROCESS_INFORMATION *pInfo, char *payload, int p_len,
 *               int p_offset, char *arg, int a_len)
 *     本: BOOL (PROCESS_INFORMATION *pProc, char *pPayload, int pLength,
 *               char *pCtx, int pCtxLength)
 *     第 1 个参数是目标进程的 PROCESS_INFORMATION 指针；末两个参数同样是
 *     上下文指针与长度，不是偏移量。
 *
 *   BeaconCleanupProcess
 *     CS: void (PROCESS_INFORMATION *pInfo)
 *     本: BOOL (PROCESS_INFORMATION *pProc)
 *     参数形态相同；本额外返回 TRUE/FALSE。
 *
 *   BeaconRegisterCallback / BeaconUnregisterCallback
 *     不同 CS 版本/生态头文件是否声明这两个函数并不一致；参数形态为
 *     (int type, void *callback, void *context)，成功返回 TRUE。
 *     回调原型见下方 BEACON_CALLBACK typedef；已注册类型的输出被回调拦截，
 *     不再进入任务结果。回调是同步调用，注册后到注销前的输出都可能进入
 *     回调；入口返回前注册的回调会延长加载器等待（至多 60 秒）。
 *
 *   BeaconUseToken
 *     CS: (HANDLE token)
 *     本: 主令牌与模拟级令牌都接受。模拟令牌直接使用；主令牌先经
 *     DuplicateTokenEx 复制成 SecurityImpersonation 级模拟令牌（句柄需要
 *     TOKEN_QUERY|TOKEN_DUPLICATE；只有 TOKEN_IMPERSONATE 的模拟令牌句柄
 *     仍可直接使用）。冒充只作用于调用线程，用 BeaconRevertToken 还原。
 *
 *   BeaconIsAdmin64
 *     本: 与 BeaconIsAdmin 完全等价（同一实现），保留该名字只为兼容。
 *
 *   BeaconAddValue
 *     CS: (void *ptr, char *value)             本: (char *key, void *value)
 *     值表以字符串键索引，值为 BOF 传入的指针。
 *
 *   BeaconGetValue / BeaconRemoveValue
 *     CS: (void *ptr)                          本: (char *key)
 *
 *   toWideChar
 *     CS: 按 ANSI 代码页转换
 *     本: 按 UTF-8（CP_UTF8）转换；max 含 NUL 结尾
 *
 * 主机信息类 API（BeaconGetUserName / BeaconGetComputerName /
 * BeaconGetProcessId / BeaconGetSessionId / BeaconGetNamedPipeName）不在
 * CS 官方公开 beacon.h 里（社区生态扩展），签名由玄同按 buffer+length
 * 约定定义；BeaconGetNamedPipeName 仅横向 SMB 叶子返回管道地址，直连
 * 后门返回 FALSE。
 *
 * 另外：宽字符动词按 MSVC 窄 printf 语义支持——%S、%ls、%ws 读 wchar_t*
 * （UTF-16 解码为 UTF-8 输出），%lc/%wc 读宽字符，%hs/%hS 强制窄字符串；
 * 浮点变参不受支持（%f/%g/%e/%a 输出「浮点参数不支持」标记），%n 被拒绝；
 * 未知的转换动词输出「不支持」标记并消耗一个参数位（后续参数不错位）；
 * 单次格式化最多读取 12 个变参。
 */

#ifndef _XUANTONG_BEACON_H_
#define _XUANTONG_BEACON_H_

#include <windows.h>

#ifdef __cplusplus
extern "C" {
#endif

/* 参数解析器：与加载器里的 DataParser 布局一致（x64 上 24 字节）。 */
typedef struct _datap {
    char *original;
    char *buffer;
    int   size;
    int   length;
} datap;

/* 格式化缓冲：与加载器里的 formatp 布局一致（x64 上 24 字节）。 */
typedef struct _formatp {
    char *original;
    char *buffer;
    int   length;
    int   size;
} formatp;

/* 输出回调类型。 */
#define CALLBACK_OUTPUT      0x00
#define CALLBACK_ERROR       0x0d
#define CALLBACK_OUTPUT_OEM  0x1e
#define CALLBACK_OUTPUT_UTF8 0x20
/* 截图（PNG/JPEG 二进制）：任务结果聚合为带标记的 base64 块，受 512 KiB
   输出上限约束，BOF 侧须自行压缩。 */
#define CALLBACK_SCREENSHOT  0x03
/* 键击（文本）：与 CALLBACK_OUTPUT 同语义呈现。 */
#define CALLBACK_KEYSTROKES  0x04

/* ---- 参数解析 ---- */

__declspec(dllimport) void  BeaconDataParse(datap *parser, char *buffer, int size);
__declspec(dllimport) int   BeaconDataInt(datap *parser);
__declspec(dllimport) short BeaconDataShort(datap *parser);
__declspec(dllimport) int   BeaconDataLength(datap *parser);
__declspec(dllimport) char *BeaconDataExtract(datap *parser, int *size);

/* ---- 格式化 ---- */

__declspec(dllimport) void  BeaconFormatAlloc(formatp *fmt, int size);
__declspec(dllimport) void  BeaconFormatReset(formatp *fmt);
__declspec(dllimport) void  BeaconFormatFree(formatp *fmt);
__declspec(dllimport) void  BeaconFormatAppend(formatp *fmt, char *data, int length);
__declspec(dllimport) void  BeaconFormatPrintf(formatp *buf, char *fmt, ...);
__declspec(dllimport) char *BeaconFormatToString(formatp *fmt, int *length);

/* ---- 输出 ---- */

__declspec(dllimport) void BeaconOutput(int type, char *data, int length);
__declspec(dllimport) void BeaconPrintf(int type, char *fmt, ...);

/* ---- 令牌 ---- */

/* 在主令牌或模拟令牌上冒充；成功返回 TRUE。主令牌需要句柄带 TOKEN_QUERY|
 * TOKEN_DUPLICATE（加载器会复制成模拟级）；模拟令牌直接使用。只影响调用
 * 线程，必须用 BeaconRevertToken 还原。 */
__declspec(dllimport) BOOL BeaconUseToken(HANDLE token);

/* 还原当前线程的模拟，成功返回 TRUE。 */
__declspec(dllimport) BOOL BeaconRevertToken(void);

/* 当前线程有效令牌是否提升；BeaconIsAdmin64 与它等价。 */
__declspec(dllimport) BOOL BeaconIsAdmin(void);
__declspec(dllimport) BOOL BeaconIsAdmin64(void);

/* ---- 进程 ---- */

/* is32 非 0 取 32 位 spawn 路径，0 取 64 位；路径写进 buffer（按 length
 * 截断并补 NUL），成功返回 TRUE。路径固定为系统 rundll32.exe，没有配置
 * 入口（见文件顶部的差异表）。 */
__declspec(dllimport) BOOL BeaconGetSpawnTo(int is32, char *buffer, int length);

/* startupInfo 可传 NULL，由加载器自建；reserved（对应 CS 的 ignoreToken）
 * 被加载器忽略——始终用 CreateProcessA，不做 CreateProcessAsUser。spawn 路径
 * 同样固定为 rundll32.exe。 */
__declspec(dllimport) BOOL BeaconSpawnTemporaryProcess(int is32, int reserved,
                                                       STARTUPINFO *startupInfo,
                                                       PROCESS_INFORMATION *pProc);

/* ---- 注入 ---- */

/* pCtx/pCtxLength 是注入后传给载荷的上下文指针与长度（不是 CS 的偏移量）。 */
__declspec(dllimport) BOOL BeaconInjectProcess(HANDLE hProcess, int pid, char *pPayload,
                                               int pLength, char *pCtx, int pCtxLength);
__declspec(dllimport) BOOL BeaconInjectTemporaryProcess(PROCESS_INFORMATION *pProc,
                                                        char *pPayload, int pLength,
                                                        char *pCtx, int pCtxLength);

/* 终止并关闭 pProc 里的进程/线程句柄、清零结构；成功返回 TRUE。 */
__declspec(dllimport) BOOL BeaconCleanupProcess(PROCESS_INFORMATION *pProc);

/* ---- 值表（进程级，以字符串键索引） ---- */

__declspec(dllimport) void  BeaconAddValue(char *key, void *value);
__declspec(dllimport) void *BeaconGetValue(char *key);
__declspec(dllimport) void  BeaconRemoveValue(char *key);

/* ---- 回调 ---- */

/* 输出回调原型：加载器按 (type, data, length, context) 调用。
 *
 * 注册时把符合该原型的函数指针转成 void* 传入（与 Cobalt Strike 的 API
 * 形态一致）：
 *
 *   static void on_output(int type, char *data, int length, void *context) {
 *       (void)type; (void)data; (void)length; (void)context;
 *   }
 *   BeaconRegisterCallback(CALLBACK_OUTPUT, (void *)on_output, NULL);
 *
 * data 只在回调期间有效，需要留存请自行拷贝；回调在触发输出的线程上同步
 * 执行，不能假设它是入口线程。已注册类型的输出被回调拦截、不再进入任务
 * 结果；回调内再输出同类型会再次进入回调（注意递归）。
 * 注册/注销成功返回 TRUE；没有活跃 BOF 会话或 callback 为空时返回 FALSE。
 * 同一类型可注册多个回调，按注册顺序调用；注销按 (type, fn, context) 精确
 * 匹配，可重复调用。 */
typedef void (*BEACON_CALLBACK)(int type, char *data, int length, void *context);

__declspec(dllimport) BOOL BeaconRegisterCallback(int type, void *callback, void *context);
__declspec(dllimport) BOOL BeaconUnregisterCallback(int type, void *callback, void *context);

/* ---- 主机信息 ---- */

/* 用户名（SAM 风格 域\用户）：取当前线程有效令牌身份，BeaconUseToken /
 * 0xB9 冒充后随之变化。写入调用方缓冲区，按 length 截断补 NUL；失败返回 0。 */
__declspec(dllimport) BOOL BeaconGetUserName(char *buffer, int length);

/* 计算机名（与上线报文同源）。 */
__declspec(dllimport) BOOL BeaconGetComputerName(char *buffer, int length);

/* 后门自身进程 ID。 */
__declspec(dllimport) int BeaconGetProcessId(void);

/* 后门进程所在的 Windows 会话 ID；取不到返回 -1（0xFFFFFFFF）。 */
__declspec(dllimport) int BeaconGetSessionId(void);

/* 管道名：仅横向 SMB 叶子返回其管道地址（如 \\.\pipe\...）；直连后门
 * 返回 FALSE 且不写缓冲区（玄同没有 CS 的常驻 SMB Beacon 管道）。 */
__declspec(dllimport) BOOL BeaconGetNamedPipeName(char *buffer, int length);

/* ---- 工具 ---- */

/* UTF-8 转 UTF-16：max 含 NUL 结尾；空串或缓冲区不足返回 0。 */
__declspec(dllimport) BOOL toWideChar(char *src, wchar_t *dst, int max);

/* 以十进制把 value 追加进格式化缓冲。 */
__declspec(dllimport) void BeaconFormatInt(formatp *fmt, int value);

/* 取解析器内 size 字节的原始指针并推进游标（不拷贝）；越界返回 NULL。 */
__declspec(dllimport) char *BeaconDataPtr(datap *parser, int size);

/* ---- 其它 ---- */

/* 玄同没有 CS profile 的自定义用户数据，恒返回 NULL。 */
__declspec(dllimport) char *BeaconGetCustomUserData(void);

#ifdef __cplusplus
}
#endif

#endif /* _XUANTONG_BEACON_H_ */
