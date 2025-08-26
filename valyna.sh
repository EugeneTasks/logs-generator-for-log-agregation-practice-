#!/bin/bash

# Название программы (для справки)
CLI_NAME="docker_cli"

# Функция для вывода справки
show_help() {
  echo "Usage: $CLI_NAME [COMMAND] [ARGS...]"
  echo ""
  echo "Commands:"
  echo "  logs-all           Collect logs from all containers"
  echo "  logs-running       Collect logs only from running containers"
  echo "  stop-all           Stop all containers"
  echo "  remove-all         Remove all containers"
  echo "  help               Show this help message"
  echo "  work-stuff        Do some work with docker compose"
  echo "  services-logs     Collect logs from docker compose services"
  echo "  kill-all          Kill all containers and bring down docker compose"
  echo ""
}

# Логика для команды logs-all
logs_all() {
  echo "Collecting logs from all containers..."
  > total_log.log # Очистка файла
  for container_id in $(docker ps -aq); do
    echo "==== Logs for container $container_id ====" >> total_log.log
    docker logs "$container_id" >> total_log.log 2>&1
  done
  echo "Logs saved to total_log.log"
}

# Логика для команды logs-running
logs_running() {
  echo "Collecting logs from running containers..."
  > total_log_running.log # Очистка файла
  for container_id in $(docker ps -q); do
    echo "==== Logs for container $container_id ====" >> total_log_running.log
    docker logs "$container_id" >> total_log_running.log 2>&1
  done
  echo "Logs saved to total_log_running.log"
}

# Логика для команды stop-all
stop_all() {
  echo "Stopping all containers..."
  docker stop $(docker ps -q)
  echo "All running containers have been stopped."
}

kill_all() {
  echo "Killing all containers..."
  docker compose -f docker-compose.monitoring.yml -f docker-compose.yml down
  echo "All running containers have been killed."
}

# Логика для команды remove-all
remove_all() {
  echo "Removing all containers..."
  docker rm -f $(docker ps -aq)
  echo "All containers have been removed."
}

work_stuff() {
  echo "Do some work"
  docker compose -f docker-compose.monitoring.yml -f docker-compose.yml down
  docker compose -f docker-compose.monitoring.yml -f docker-compose.yml up -d --force-recreate
  echo "Work done"
}

services_logs() {
  echo $(docker compose -f docker-compose.yml logs ) >> services.log
  echo "Logs saved to services.log"
}

# Основной блок обработчика команд
case "$1" in
  logs-all)
    logs_all
    ;;
  logs-running)
    logs_running
    ;;
  stop-all)
    stop_all 
    ;;
  remove-all)
    remove_all
    ;;
  work-stuff)
    work_stuff
    ;;
  services-logs)
    services_logs
    ;;
  kill-all)
    kill_all
    ;;
  help|--help|-h)
    show_help
    ;;
  *)
    echo "Unknown command: $1"
    show_help
    ;;
esac