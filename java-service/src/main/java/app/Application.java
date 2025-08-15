package app;

import app.http.LoggingFilter;
import jakarta.servlet.Filter;
import org.springframework.boot.SpringApplication;
import org.springframework.boot.autoconfigure.SpringBootApplication;
import org.springframework.boot.WebApplicationType;
import org.springframework.boot.web.servlet.FilterRegistrationBean;
import org.springframework.context.annotation.Bean;

import java.util.HashMap;
import java.util.Map;
import java.util.TimeZone;

@SpringBootApplication
public class Application {
    public static void main(String[] args) {
        // Ensure UTC timezone
        TimeZone.setDefault(TimeZone.getTimeZone("UTC"));

        SpringApplication app = new SpringApplication(Application.class);
        app.setWebApplicationType(WebApplicationType.SERVLET);

        // Parse LISTEN_ADDR env: format host:port or :port or port
        String listen = System.getenv().getOrDefault("LISTEN_ADDR", "0.0.0.0:8080");
        String host = "0.0.0.0";
        String port = "8080";
        if (listen.contains(":")) {
            String[] parts = listen.split(":", 2);
            if (!parts[0].isEmpty()) host = parts[0];
            if (!parts[1].isEmpty()) port = parts[1];
        } else if (!listen.isEmpty()) {
            port = listen;
        }
        Map<String, Object> props = new HashMap<>();
        props.put("server.address", host);
        props.put("server.port", port);
        app.setDefaultProperties(props);

        app.run(args);
    }

    @Bean
    public FilterRegistrationBean<Filter> loggingFilterRegistration() {
        String svc = System.getenv().getOrDefault("SERVICE_NAME", "java-service");
        FilterRegistrationBean<Filter> reg = new FilterRegistrationBean<>();
        reg.setFilter(new LoggingFilter(svc));
        reg.addUrlPatterns("/*");
        reg.setOrder(1);
        return reg;
    }
}
