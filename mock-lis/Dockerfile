# Mock API ЛИС для тестирования kv_lab_stat_analys без реальной ЛИС.
FROM golang:1.23-alpine AS build
WORKDIR /src
COPY go.mod ./
COPY *.go ./
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /mock-lis .

FROM scratch
COPY --from=build /mock-lis /mock-lis
ENV MOCK_LIS_ADDR=":8080"
EXPOSE 8080
ENTRYPOINT ["/mock-lis"]
