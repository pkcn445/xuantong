/*
 * hostinfo —— 玄同 BOF 主机信息 API 验证样例（Windows x64）
 *
 * 功能：调用 5 个主机信息 Beacon API（用户名 / 计算机名 / PID / 会话 ID /
 *       管道名）并回传；顺带演示 3 个工具 API（toWideChar / BeaconFormatInt /
 *       BeaconDataPtr）。可选参数 selftest=1 时额外发出一段内嵌 PNG（走
 *       截图回调 CALLBACK_SCREENSHOT），并用 BEACON_CALLBACK 注册/注销一个
 *       键击回调，验证「已注册类型的输出被拦截、不再进入任务结果」。
 *
 * Beacon API 的声明来自玄同插件 SDK 的头文件：
 *   #include "xuantong_beacon.h"
 *
 * 编译（不链接，产物为 COFF 对象）：
 *   x86_64-w64-mingw32-gcc -c -O2 \
 *     -fno-stack-protector \
 *     -fno-asynchronous-unwind-tables -fno-unwind-tables \
 *     -mno-stack-arg-probe -I <sdk>/pluginsdk/include \
 *     hostinfo.c -o main.o
 */

#include "xuantong_beacon.h"

/* WideCharToMultiByte / lstrlenW 由 windows.h 声明，走普通 DLL 导入槽。 */

#define BUF_CAP 512

/* 1x1 透明 PNG（68 字节，md5 c5af1d0eb19ee8b9d16078c7a855efe5）。
   selftest 模式下经 CALLBACK_SCREENSHOT 原样发出；任务结果里的 base64
   块解码后应与这串字节逐字节一致。 */
static const unsigned char selftest_png[] = {
    0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a, 0x00, 0x00, 0x00, 0x0d,
    0x49, 0x48, 0x44, 0x52, 0x00, 0x00, 0x00, 0x01, 0x00, 0x00, 0x00, 0x01,
    0x08, 0x06, 0x00, 0x00, 0x00, 0x1f, 0x15, 0xc4, 0x89, 0x00, 0x00, 0x00,
    0x0b, 0x49, 0x44, 0x41, 0x54, 0x78, 0x9c, 0x63, 0x60, 0x00, 0x02, 0x00,
    0x00, 0x05, 0x00, 0x01, 0x7a, 0x5e, 0xab, 0x3f, 0x00, 0x00, 0x00, 0x00,
    0x49, 0x45, 0x4e, 0x44, 0xae, 0x42, 0x60, 0x82,
};

/* 回调上下文：加载器把注册时传入的 context 原样回传，回调只负责攒数据。 */
typedef struct {
    char data[256];
    int  length;
    int  calls;
} cb_capture;

/* 键击回调：只接收 CALLBACK_KEYSTROKES，把内容拷进上下文。它是同步回调，
   在 BeaconOutput 的调用线程上执行，不能阻塞太久。 */
static void keystroke_capture(int type, char *data, int length, void *context) {
    cb_capture *cap = (cb_capture *)context;
    int i;

    if (type != CALLBACK_KEYSTROKES || cap == 0) {
        return;
    }
    cap->calls++;
    for (i = 0; i < length && cap->length < (int)sizeof(cap->data); i++) {
        cap->data[cap->length++] = data[i];
    }
}

/* 不依赖 CRT 的 strlen/输出小工具：BOF 不经过 CRT 初始化。 */
static void emit_keystrokes(const char *text) {
    int n = 0;
    while (text[n] != 0) {
        n++;
    }
    BeaconOutput(CALLBACK_KEYSTROKES, (char *)text, n);
}

static void report_user(void) {
    char user[BUF_CAP];
    WCHAR wide[BUF_CAP];
    char back[BUF_CAP];

    if (!BeaconGetUserName(user, sizeof(user))) {
        BeaconPrintf(CALLBACK_OUTPUT, "user   : <unavailable>\n");
        return;
    }
    if (toWideChar(user, wide, BUF_CAP) &&
        WideCharToMultiByte(CP_UTF8, 0, wide, -1, back, sizeof(back), NULL, NULL)) {
        BeaconPrintf(CALLBACK_OUTPUT, "user   : %s (toWideChar roundtrip %d wide chars)\n",
                     back, lstrlenW(wide));
    } else {
        BeaconPrintf(CALLBACK_OUTPUT, "user   : %s (toWideChar failed)\n", user);
    }
}

static void report_computer(void) {
    char computer[BUF_CAP];
    if (BeaconGetComputerName(computer, sizeof(computer))) {
        BeaconPrintf(CALLBACK_OUTPUT, "host   : %s\n", computer);
    } else {
        BeaconPrintf(CALLBACK_OUTPUT, "host   : <unavailable>\n");
    }
}

/* pid 行用 BeaconFormatInt 拼装再整体输出，顺带演示格式化 API。 */
static void report_pid(void) {
    formatp fmt;
    int len = 0;
    char *line;

    BeaconFormatAlloc(&fmt, 256);
    BeaconFormatAppend(&fmt, "pid    : ", 9);
    BeaconFormatInt(&fmt, BeaconGetProcessId());
    line = BeaconFormatToString(&fmt, &len);
    BeaconOutput(CALLBACK_OUTPUT, line, len);
    BeaconFormatFree(&fmt);
}

static void report_session(void) {
    int sid = BeaconGetSessionId();
    if (sid < 0) {
        BeaconPrintf(CALLBACK_OUTPUT, "session: <unavailable>\n");
    } else {
        BeaconPrintf(CALLBACK_OUTPUT, "session: %d\n", sid);
    }
}

static void report_pipe(void) {
    char pipe[BUF_CAP];
    if (BeaconGetNamedPipeName(pipe, sizeof(pipe))) {
        BeaconPrintf(CALLBACK_OUTPUT, "pipe   : %s\n", pipe);
    } else {
        BeaconPrintf(CALLBACK_OUTPUT, "pipe   : (direct beacon, no lateral pipe)\n");
    }
}

static void selftest_callbacks(void) {
    cb_capture cap;
    BEACON_CALLBACK cb = keystroke_capture;

    BeaconOutput(CALLBACK_SCREENSHOT, (char *)selftest_png, (int)sizeof(selftest_png));

    /* 注册前：这条键击输出会进入任务结果。 */
    emit_keystrokes("keystrokes: before callback registration\r\n");

    cap.length = 0;
    cap.calls = 0;
    if (!BeaconRegisterCallback(CALLBACK_KEYSTROKES, (void *)cb, &cap)) {
        BeaconPrintf(CALLBACK_OUTPUT, "callback: register returned FALSE (no active BOF session?)\n");
        return;
    }

    /* 注册后：这两条键击输出被回调拦截，任务结果里看不到，只在 cap 里。 */
    emit_keystrokes("keystrokes: intercepted line 1\r\n");
    emit_keystrokes("keystrokes: intercepted line 2\r\n");

    if (!BeaconUnregisterCallback(CALLBACK_KEYSTROKES, (void *)cb, &cap)) {
        BeaconPrintf(CALLBACK_OUTPUT, "callback: unregister returned FALSE\n");
    }

    /* 注销后：这条键击输出重新进入任务结果。 */
    emit_keystrokes("keystrokes: after callback unregistration\r\n");

    /* 回显回调实际攒到的内容，证明拦截生效。 */
    BeaconPrintf(CALLBACK_OUTPUT, "callback: intercepted %d call(s), %d bytes\n",
                 cap.calls, cap.length);
    if (cap.length > 0) {
        BeaconOutput(CALLBACK_OUTPUT, cap.data, cap.length);
    }
}

void go(char *args, int len) {
    datap parser;
    int selftest = 0;
    char *raw;

    /* 参数读取用 BeaconDataPtr（原始指针、不拷贝），演示工具 API。 */
    BeaconDataParse(&parser, args, len);
    if (BeaconDataLength(&parser) >= 4) {
        raw = BeaconDataPtr(&parser, 4);
        if (raw) {
            selftest = *(int *)raw;
        }
    }

    report_user();
    report_computer();
    report_pid();
    report_session();
    report_pipe();

    if (selftest) {
        BeaconPrintf(CALLBACK_OUTPUT, "selftest: emitting screenshot (%d bytes) and keystrokes\n",
                     (int)sizeof(selftest_png));
        selftest_callbacks();
    }
}
