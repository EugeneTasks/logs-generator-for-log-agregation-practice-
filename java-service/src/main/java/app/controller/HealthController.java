package app.controller;

import app.model.HealthResponse;
import org.springframework.beans.factory.annotation.Value;
import org.springframework.web.bind.annotation.GetMapping;
import org.springframework.web.bind.annotation.RestController;

import java.time.Instant;
import java.time.ZoneOffset;
import java.time.format.DateTimeFormatter;

@RestController
public class HealthController {

    @Value("${SERVICE_NAME:java-service}")
    private String serviceName;

    private static final DateTimeFormatter TS_FMT = DateTimeFormatter.ofPattern("yyyy-MM-dd'T'HH:mm:ss'Z'").withZone(ZoneOffset.UTC);

    @GetMapping("/v1/health")
    public HealthResponse health() {
        String ts = TS_FMT.format(Instant.now());
        return new HealthResponse("ok", serviceName, ts);
    }
}
