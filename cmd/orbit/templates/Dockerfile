FROM golang:1.26-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 go build -o /out/app .

FROM alpine:3.22
RUN adduser -D -h /data orbit
COPY --from=build /out/app /usr/local/bin/app
USER orbit
WORKDIR /data
ENV PORT=8080 DB_URL=sqlite:/data/orbit.db ENV=production
VOLUME /data
EXPOSE 8080
ENTRYPOINT ["app"]
CMD ["serve"]
