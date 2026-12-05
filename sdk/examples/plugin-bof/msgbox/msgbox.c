/*
 * msgbox —— 玄同 BOF 插件加载测试样例（Windows x64）
 *
 * 功能：读取打包参数 text（Z 类型：uint32 长度前缀 + UTF-8 字节），
 *       转换为 UTF-16 后弹出消息框，并把文本长度与 MessageBoxW 返回值
 *       通过 BeaconPrintf 回传，便于确认整条加载链路。
 *
 * Beacon API 的声明来自玄同插件 SDK 的头文件，不必手写 dllimport 声明：
 *   #include "xuantong_beacon.h"
 *
 * 编译（不链接，产物为 COFF 对象）：
 *   x86_64-w64-mingw32-gcc -c -O2 \
 *     -fno-stack-protector \
 *     -fno-asynchronous-unwind-tables -fno-unwind-tables \
 *     -mno-stack-arg-probe -I <sdk>/pluginsdk/include \
 *     msgbox.c -o main.o
 */

#include "xuantong_beacon.h"

/* MultiByteToWideChar 与 MessageBoxW 由 windows.h 声明，不由加载器提供：
   它们走普通的 DLL 导入槽，与 Beacon API 无关。 */

/* CP_UTF8 / MB_OK / MB_ICONINFORMATION / MB_TOPMOST 由 windows.h 提供。 */

#define TEXT_CAP 1024

void go(char *args, int len) {
    datap parser;
    int text_len = 0;
    char *text = 0;
    WCHAR wtext[TEXT_CAP];
    int wlen;
    int ret;

    BeaconDataParse(&parser, args, len);
    if (len > 0) {
        text = BeaconDataExtract(&parser, &text_len);
    }

    /* 参数缺失或为空时用内置兜底文本，保证单独加载也能看到弹窗。 */
    if (text == 0 || text_len <= 0) {
        static const char fallback[] = "Hello from Xuantong BOF!";
        text = (char *)fallback;
        text_len = (int)(sizeof(fallback) - 1);
    }
    if (text_len > TEXT_CAP - 1) {
        text_len = TEXT_CAP - 1;
    }

    wlen = MultiByteToWideChar(CP_UTF8, 0, text, text_len, wtext, TEXT_CAP - 1);
    if (wlen <= 0) {
        BeaconPrintf(CALLBACK_OUTPUT, "msgbox: UTF-8 转 UTF-16 失败\n");
        return;
    }
    wtext[wlen] = 0;

    BeaconPrintf(CALLBACK_OUTPUT, "msgbox: 即将弹窗，文本 %d 字节\n", text_len);
    /* 同步弹窗：点击确定后本任务才回传结果；心跳在独立 goroutine，不受影响。 */
    ret = MessageBoxW(0, wtext, L"Xuantong BOF", MB_OK | MB_ICONINFORMATION | MB_TOPMOST);
    BeaconPrintf(CALLBACK_OUTPUT, "msgbox: MessageBoxW 返回 %d\n", ret);
}
