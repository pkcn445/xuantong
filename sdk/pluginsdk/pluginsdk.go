// Package pluginsdk 是玄同的插件开发 SDK：面向第三方插件作者，提供插件包格式的
// 唯一事实来源。
//
// 平台上共有三类插件形态——Windows x64 的 BOF（COFF 对象，在后门进程内加载执行）、
// Windows x64 的整 PE 映像（bof-pe，在后门进程内内存加载）与 Linux 的 ELF 可执行文件
// （在目标机上以子进程执行）。三者共用同一个包结构（单一顶层目录的 zip，内含
// config.json 与载荷），差异只在 config.json 的文件类型与执行方式字段上，因此这里用
// 同一个配置模型承载：
//
//   - Config / ParseConfig：config.json 的统一模型，平台侧与作者侧共用；
//   - Category / NormalizeCategory：插件分类目录与别名归一（作者声明、
//     平台归档与界面分类共用同一份口径）；
//   - Manifest / Pack：BOF 清单与 CS 兼容的 bof_pack 参数打包；
//   - NormalizeArch：插件声明架构的别名归一；
//   - FindPayload / ValidatePayload：载荷定位与头级校验（COFF / ELF）；
//   - Build：把源码目录打成符合平台约定的插件包；
//   - BeaconAPIFunctions 与 include/xuantong_beacon.h：C 语言 BOF 作者的
//     Beacon API 声明。
//
// 本包只覆盖插件的「开发与校验」面，不覆盖插件的运行：插件由后门在目标机上加载
// 执行，插件加载任务（0xA8）的协议见 docs/rpc-spec.md。
package pluginsdk
