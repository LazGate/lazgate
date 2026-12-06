#!/bin/bash
set -euo pipefail
# Maintenance must remain stopped. Restart both consumers only if already active.
systemctl try-restart lazgate-masque-agent.service
systemctl try-restart laz-masque.service
