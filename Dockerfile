FROM node:22-alpine AS ui
WORKDIR /ui
COPY web/package.json web/package-lock.json ./
RUN npm ci --no-fund --no-audit
COPY web/ ./
RUN npm test && npm run build

FROM golang:1.26-alpine AS server
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY cmd/ cmd/
COPY internal/ internal/
ENV CGO_ENABLED=0
RUN go test -trimpath ./...
RUN go build -trimpath -o /kuseg ./cmd/kuseg

FROM scratch
COPY --from=server /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/ca-certificates.crt
COPY --from=server /kuseg /kuseg
COPY --from=ui /ui/dist /web/dist
USER 65532:65532
EXPOSE 8088
ENTRYPOINT ["/kuseg","-web","/web/dist"]
CMD ["-addr",":8088"]
