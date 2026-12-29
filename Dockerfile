FROM golang:1.27-alpine AS build
WORKDIR /src
COPY go.mod ./
COPY src/ ./src/
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /doi-oa-referral ./src

FROM scratch
COPY --from=build /doi-oa-referral /doi-oa-referral
USER 65534
EXPOSE 8080
ENTRYPOINT ["/doi-oa-referral"]
CMD ["serve", "-table", "/data/table.csv"]
