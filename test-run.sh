#!/bin/bash

# EHV Organizer 测试环境启停脚本
# 用法: ./test-run.sh [start|stop|restart|status]

PROJECT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
BACKEND_PID_FILE="/tmp/ehv-backend.pid"
FRONTEND_PID_FILE="/tmp/ehv-frontend.pid"
BACKEND_LOG="/tmp/ehv-backend.log"
FRONTEND_LOG="/tmp/ehv-frontend.log"

# 颜色定义
RED='\033[0;31m'
GREEN='\033[0;32m'
YELLOW='\033[1;33m'
NC='\033[0m' # No Color

# 检查进程是否存在
is_running() {
    local pid_file="$1"
    if [ -f "$pid_file" ]; then
        local pid=$(cat "$pid_file")
        if ps -p "$pid" > /dev/null 2>&1; then
            return 0
        fi
    fi
    return 1
}

# 获取进程 PID
get_pid() {
    local pid_file="$1"
    if [ -f "$pid_file" ]; then
        cat "$pid_file"
    fi
}

# 启动后端
start_backend() {
    if is_running "$BACKEND_PID_FILE"; then
        echo -e "${YELLOW}⚠ 后端已在运行 (PID: $(get_pid $BACKEND_PID_FILE))${NC}"
        return 0
    fi

    # 检查端口是否被占用
    local port_pid=$(lsof -ti :8000 2>/dev/null)
    if [ -n "$port_pid" ]; then
        echo -e "${YELLOW}⚠ 端口 8000 被占用，正在停止进程...${NC}"
        kill $port_pid 2>/dev/null
        sleep 2
    fi

    echo -e "${GREEN}▶ 启动后端...${NC}"
    cd "$PROJECT_DIR"
    nohup uv run ehv-organizer > "$BACKEND_LOG" 2>&1 &
    local pid=$!
    echo $pid > "$BACKEND_PID_FILE"

    # 等待启动
    sleep 3
    if is_running "$BACKEND_PID_FILE"; then
        echo -e "${GREEN}✓ 后端启动成功 (PID: $pid)${NC}"
        echo -e "  地址: http://127.0.0.1:8000"
        echo -e "  日志: $BACKEND_LOG"
        return 0
    else
        echo -e "${RED}✗ 后端启动失败${NC}"
        cat "$BACKEND_LOG"
        return 1
    fi
}

# 启动前端
start_frontend() {
    if is_running "$FRONTEND_PID_FILE"; then
        echo -e "${YELLOW}⚠ 前端已在运行 (PID: $(get_pid $FRONTEND_PID_FILE))${NC}"
        return 0
    fi

    # 检查端口是否被占用
    local port_pid=$(lsof -ti :3000 2>/dev/null)
    if [ -n "$port_pid" ]; then
        echo -e "${YELLOW}⚠ 端口 3000 被占用，正在停止进程...${NC}"
        kill $port_pid 2>/dev/null
        sleep 2
    fi

    echo -e "${GREEN}▶ 启动前端...${NC}"
    cd "$PROJECT_DIR/src/ehv_organizer/frontend"
    nohup npm run dev > "$FRONTEND_LOG" 2>&1 &
    local pid=$!
    echo $pid > "$FRONTEND_PID_FILE"

    # 等待启动
    sleep 3
    if is_running "$FRONTEND_PID_FILE"; then
        local port=$(grep -o 'http://localhost:[0-9]*' "$FRONTEND_LOG" | head -1 | grep -o '[0-9]*$')
        echo -e "${GREEN}✓ 前端启动成功 (PID: $pid)${NC}"
        echo -e "  地址: http://localhost:${port:-3000}"
        echo -e "  日志: $FRONTEND_LOG"
        return 0
    else
        echo -e "${RED}✗ 前端启动失败${NC}"
        cat "$FRONTEND_LOG"
        return 1
    fi
}

# 停止后端
stop_backend() {
    if ! is_running "$BACKEND_PID_FILE"; then
        echo -e "${YELLOW}⚠ 后端未运行${NC}"
        return 0
    fi

    local pid=$(get_pid "$BACKEND_PID_FILE")
    echo -e "${GREEN}▶ 停止后端 (PID: $pid)...${NC}"
    kill "$pid" 2>/dev/null
    sleep 1

    # 如果还在运行，强制停止
    if ps -p "$pid" > /dev/null 2>&1; then
        kill -9 "$pid" 2>/dev/null
        sleep 1
    fi

    rm -f "$BACKEND_PID_FILE"
    echo -e "${GREEN}✓ 后端已停止${NC}"
}

# 停止前端
stop_frontend() {
    if ! is_running "$FRONTEND_PID_FILE"; then
        echo -e "${YELLOW}⚠ 前端未运行${NC}"
        return 0
    fi

    local pid=$(get_pid "$FRONTEND_PID_FILE")
    echo -e "${GREEN}▶ 停止前端 (PID: $pid)...${NC}"
    kill "$pid" 2>/dev/null
    sleep 1

    # 如果还在运行，强制停止
    if ps -p "$pid" > /dev/null 2>&1; then
        kill -9 "$pid" 2>/dev/null
        sleep 1
    fi

    rm -f "$FRONTEND_PID_FILE"
    echo -e "${GREEN}✓ 前端已停止${NC}"
}

# 显示状态
show_status() {
    echo -e "${GREEN}📊 EHV Organizer 服务状态${NC}"
    echo "─────────────────────────────"

    if is_running "$BACKEND_PID_FILE"; then
        echo -e "后端: ${GREEN}✓ 运行中${NC} (PID: $(get_pid $BACKEND_PID_FILE))"
        echo -e "      http://127.0.0.1:8000"
    else
        echo -e "后端: ${RED}✗ 未运行${NC}"
    fi

    if is_running "$FRONTEND_PID_FILE"; then
        local port=$(grep -o 'http://localhost:[0-9]*' "$FRONTEND_LOG" 2>/dev/null | head -1 | grep -o '[0-9]*$')
        echo -e "前端: ${GREEN}✓ 运行中${NC} (PID: $(get_pid $FRONTEND_PID_FILE))"
        echo -e "      http://localhost:${port:-3000}"
    else
        echo -e "前端: ${RED}✗ 未运行${NC}"
    fi

    echo "─────────────────────────────"
}

# 显示帮助
show_help() {
    echo "EHV Organizer 测试环境启停脚本"
    echo ""
    echo "用法: $0 [命令]"
    echo ""
    echo "命令:"
    echo "  start     启动前后端服务"
    echo "  stop      停止前后端服务"
    echo "  restart   重启前后端服务"
    echo "  status    显示服务状态"
    echo "  logs      查看实时日志"
    echo "  help      显示此帮助信息"
    echo ""
    echo "示例:"
    echo "  $0 start    # 启动服务"
    echo "  $0 stop     # 停止服务"
    echo "  $0 restart  # 重启服务"
    echo "  $0 status   # 查看状态"
}

# 查看日志
show_logs() {
    echo -e "${GREEN}📋 实时日志 (Ctrl+C 退出)${NC}"
    echo "─────────────────────────────"
    tail -f "$BACKEND_LOG" "$FRONTEND_LOG"
}

# 主函数
main() {
    case "${1:-help}" in
        start)
            start_backend
            start_frontend
            echo ""
            show_status
            ;;
        stop)
            stop_frontend
            stop_backend
            ;;
        restart)
            stop_frontend
            stop_backend
            echo ""
            start_backend
            start_frontend
            echo ""
            show_status
            ;;
        status)
            show_status
            ;;
        logs)
            show_logs
            ;;
        help|--help|-h)
            show_help
            ;;
        *)
            echo -e "${RED}错误: 未知命令 '$1'${NC}"
            echo ""
            show_help
            exit 1
            ;;
    esac
}

main "$@"
