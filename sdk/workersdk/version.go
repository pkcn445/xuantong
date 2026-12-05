package workersdk

// Version 是 SDK 的发布版本，与 SDK/VERSION、平台发布包版本保持一致。
//
// 第三方节点的 Options.Version 未填时，五类 SDK 包用它作为节点自述版本；
// 实现者可以填自己的版本号，但不应小于当前 SDK 版本。
const Version = "1.0.0"
