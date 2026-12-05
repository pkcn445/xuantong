#!/bin/bash
# 薄封装：真正的构建脚本在 build/scripts/ 下。
#   ./build.sh [docker|up|stop|restart|down|ps|logs|release|frontend|backend|package|nodes|clean] [节点...]
#   缺省 docker；节点短名 master/http/pty/file/nc，缺省全部（详见 build/README.md）
exec "$(dirname "$0")/build/scripts/build.sh" "$@"
