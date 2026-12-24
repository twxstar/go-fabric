# ARM32 交叉编译环境变量配置（如未持久化可执行以下命令）：
# cat >> ~/.bashrc << 'EOF'
# export ARM32_CC=/home/devcontainers/gcc_32/gcc-arm-none-linux-gnueabihf/bin/arm-none-linux-gnueabihf-gcc
# EOF
# source ~/.bashrc

# : "${ARM32_CC:?ARM32_CC 未设置，请先 source ~/.bashrc}"

export GOOS=linux
export GOARCH=arm
# export CC="$ARM32_CC"
# export CGO_ENABLED=0

releasedate="$(date  '+%Y%m%d%H%M%S')"
go build -ldflags="-s -w -X 'main.PublishDate=$releasedate'" -o out/arm32/matter.test  ./examples/reference-bridge

export GOOS=linux
export GOARCH=amd64
# unset CC
# export CGO_ENABLED=0
