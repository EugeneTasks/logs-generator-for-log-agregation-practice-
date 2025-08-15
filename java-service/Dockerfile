# Builder stage
FROM maven:3.9.6-eclipse-temurin-21 AS build
WORKDIR /src
COPY pom.xml .
COPY src ./src
RUN mvn -DskipTests package -DskipITs

# Runtime stage
FROM eclipse-temurin:21-jre
WORKDIR /app
COPY --from=build /src/target/java-service-0.1.0.jar /app/app.jar

# Non-root user
RUN addgroup --system appgroup && adduser --system --ingroup appgroup appuser
USER appuser

ENV SERVICE_NAME=java-service \
    LISTEN_ADDR=0.0.0.0:8080 \
    TZ=UTC

EXPOSE 8080

ENTRYPOINT ["java","-jar","/app/app.jar"]
