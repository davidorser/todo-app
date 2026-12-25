# The recipe for the to-do app's container. It has two stages, and only the
# last one is kept, so the Go compiler doesn't end up in the finished image.

# Stage 1: a Linux that has Go installed compiles the program.
FROM golang:1.27 AS build
WORKDIR /src
# The libraries are downloaded in a step of their own. Docker remembers finished
# steps, so changing the app's code doesn't download them again.
COPY go.mod go.sum ./
RUN go mod download
COPY . .
# CGO_ENABLED=0 leaves out C code, so the program needs no system libraries.
RUN CGO_ENABLED=0 go build -o /todo .

# Stage 2: "scratch" is an empty image, without even a shell. The program is
# the only file in it.
FROM scratch
COPY --from=build /todo /app/todo
WORKDIR /app/data
ENTRYPOINT ["/app/todo"]
CMD ["serve", "-users", "/app/data/users.txt"]
