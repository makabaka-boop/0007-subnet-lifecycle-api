# syntax=docker/dockerfile:1

# 原始项目 Dockerfile（供常规用途参考，评测使用 benzhi.Dockerfile）。
# 本项目依赖 mattn/go-sqlite3（CGO），需要 gcc 工具链。

FROM golang:1.22

WORKDIR /app

COPY go.mod go.sum ./
RUN go mod download

COPY . .

RUN go build ./...

CMD ["bash"]
