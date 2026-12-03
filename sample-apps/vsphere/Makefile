VM_NAME ?= vsphere-sample-app
CONFIG_FILE_DIR := jinja/variables
CONFIG_FILE := $(CONFIG_FILE_DIR)/cloud-init.yaml
LOKI_INSTANCE ?= your-loki-instance:3100
PROMETHEUS_INSTANCE ?= your-prometheus-instance:9090

# Import last to ensure expected parameters are set and available to import from this file
include ../Makefile

.PHONY: run run-ci stop render-config launch-vm clean defaultconfig vcsim

run: launch-vm vcsim
	@echo "VM $(VM_NAME) launched and configured."

run-ci: clean defaultconfig launch-vm vcsim
	@echo "Running in CI mode"

stop:
	@multipass stop $(VM_NAME)
	@multipass delete --purge $(VM_NAME)

render-config:
	@docker run --rm -v $(shell pwd)/jinja/templates:/templates -v $(shell pwd)/jinja/variables:/variables dinutac/jinja2docker:latest /templates/cloud-init-template.yaml /variables/cloud-init.yaml --format=yaml > cloud-init.yaml

vcsim:
	@multipass transfer ./vcsim $(VM_NAME):/home/ubuntu -r
	@multipass exec $(VM_NAME) -- bash -c "cd ./vcsim && sudo docker compose -f docker-compose.vcsim.yml up -d --build"
	@multipass exec $(VM_NAME) -- bash -c 'for i in $$(seq 1 60); do curl -skf https://localhost:8989/about > /dev/null && echo "vcsim ready after $$((i * 5))s" && exit 0; sleep 5; done; echo "vcsim not answering after 300s"; exit 1'

launch-vm: render-config
	@multipass launch 24.04 -n $(VM_NAME) --cpus 2 --memory 4G --disk 10G --cloud-init cloud-init.yaml

clean:
	@rm -f cloud-init.yaml
	@rm -rf $(CONFIG_FILE_DIR)

defaultconfig:
	@if [ -f $(CONFIG_FILE) ]; then echo "$(CONFIG_FILE) already exists"; exit 0; fi; \
	mkdir -p $(CONFIG_FILE_DIR); \
	echo "prom_url: http://$(PROMETHEUS_INSTANCE)/api/v1/push" >> $(CONFIG_FILE); \
	echo "prom_user: your_prometheus_username" >> $(CONFIG_FILE); \
	echo "prom_pass: your_prometheus_password" >> $(CONFIG_FILE); \
	echo "loki_url: http://$(LOKI_INSTANCE)/loki/api/v1/push" >> $(CONFIG_FILE); \
	echo "loki_user: your_loki_username" >> $(CONFIG_FILE); \
	echo "loki_pass: your_loki_password" >> $(CONFIG_FILE)
