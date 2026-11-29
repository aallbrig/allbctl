# -*- mode: ruby -*-
# vi: set ft=ruby :

# Installs allbctl in a Linux guest.
#
# The guest gets the binary that `task build-all` cross-compiles for its own
# architecture: allbctl_linux_amd64 or allbctl_linux_arm64 in the repository
# root, which is synced to /vagrant. bin/allbctl is NOT used: `task build`
# builds it for the host, so on a macOS or Windows host it is not a Linux
# binary and cannot run in the guest.
#
# A missing or unusable artifact fails the provisioning instead of leaving a
# guest without allbctl.
INSTALL_LINUX_ALLBCTL = <<-'SHELL'.strip
      case "$(uname -m)" in
        x86_64|amd64)  allbctl_arch=amd64 ;;
        aarch64|arm64) allbctl_arch=arm64 ;;
        *)
          echo "ERROR: no allbctl build for this guest's architecture ($(uname -m))." >&2
          echo "  'task build-all' builds linux/amd64 and linux/arm64." >&2
          exit 1
          ;;
      esac
      allbctl_artifact="/vagrant/allbctl_linux_${allbctl_arch}"

      if [ ! -f "$allbctl_artifact" ]; then
        echo "ERROR: $allbctl_artifact not found." >&2
        echo "  It is the Linux build of allbctl for this guest: allbctl_linux_${allbctl_arch} in the repository root." >&2
        echo "  On the host, run 'task build-all', then provision this machine again with 'vagrant provision'." >&2
        exit 1
      fi

      install -m 0755 "$allbctl_artifact" /usr/local/bin/allbctl
      if ! /usr/local/bin/allbctl version; then
        echo "ERROR: $allbctl_artifact does not run in this guest." >&2
        echo "  Rebuild it on the host with 'task build-all'." >&2
        exit 1
      fi
      echo "✓ Installed $allbctl_artifact as /usr/local/bin/allbctl"
SHELL

Vagrant.configure("2") do |config|
  # Ubuntu 24.04 LTS test environment
  # Prerequisites: run `task build-all` first to produce allbctl_linux_<arch>
  #
  # The box is Bento's: Canonical publishes no Vagrant box for 24.04 (there
  # is no ubuntu/noble64; ubuntu/jammy64, 22.04, was its last), and Bento's
  # is built for VirtualBox on both amd64 and arm64 hosts.
  config.vm.define "ubuntu" do |ubuntu|
    ubuntu.vm.box = "bento/ubuntu-24.04"
    ubuntu.vm.hostname = "allbctl-ubuntu-test"
    
    ubuntu.vm.provider "virtualbox" do |vb|
      vb.name = "allbctl-ubuntu-test"
      vb.memory = "2048"
      vb.cpus = 2
    end
    
    ubuntu.vm.network "private_network", type: "dhcp"
    ubuntu.vm.synced_folder ".", "/vagrant"
    
    ubuntu.vm.provision "shell", inline: <<-SHELL
      set -e
      echo "Setting up Ubuntu test environment for allbctl..."
      
      # Update package lists
      apt-get update -qq
      
      # Install basic dependencies
      apt-get install -y git curl
      
      #{INSTALL_LINUX_ALLBCTL}
      
      echo ""
      echo "========================================"
      echo "Ubuntu Test Environment Ready!"
      echo "========================================"
      echo ""
      echo "To test allbctl:"
      echo "  vagrant ssh ubuntu"
      echo "  allbctl status"
      echo "  allbctl bootstrap status"
      echo ""
      echo "This VM is disposable, so it is also the place to try the command"
      echo "that changes the machine it runs on (creates directories, installs"
      echo "tools, sets up dotfiles):"
      echo "  allbctl bootstrap install"
      echo "  allbctl bootstrap status"
      echo "Run it here, in the guest - not on a machine you care about -"
      echo "and start over with: vagrant destroy -f ubuntu && vagrant up ubuntu"
      echo ""
    SHELL
  end

  # Arch Linux Development Environment
  # Prerequisites: run `task build-all` first to produce allbctl_linux_<arch>
  config.vm.define "arch" do |arch|
    arch.vm.box = "archlinux/archlinux"
    arch.vm.hostname = "allbctl-arch-test"
    
    arch.vm.provider "virtualbox" do |vb|
      vb.name = "allbctl-arch-test"
      vb.memory = "2048"
      vb.cpus = 2
    end
    
    arch.vm.network "private_network", type: "dhcp"
    arch.vm.synced_folder ".", "/vagrant"
    
    arch.vm.provision "shell", inline: <<-SHELL
      set -e
      echo "Setting up Arch Linux test environment for allbctl..."
      
      # Update system
      pacman -Syu --noconfirm --needed
      
      # Install basic dependencies
      pacman -S --noconfirm --needed git curl
      
      #{INSTALL_LINUX_ALLBCTL}
      
      echo ""
      echo "========================================"
      echo "Arch Linux Test Environment Ready!"
      echo "========================================"
      echo ""
      echo "To test allbctl:"
      echo "  vagrant ssh arch"
      echo "  allbctl status"
      echo "  allbctl bootstrap status"
      echo ""
      echo "This VM is disposable, so it is also the place to try the command"
      echo "that changes the machine it runs on (creates directories, installs"
      echo "tools, sets up dotfiles):"
      echo "  allbctl bootstrap install"
      echo "  allbctl bootstrap status"
      echo "Run it here, in the guest - not on a machine you care about -"
      echo "and start over with: vagrant destroy -f arch && vagrant up arch"
      echo ""
    SHELL
  end

  # Windows 10 Development/Test Environment for allbctl
  # Prerequisites: run `task build-all` first to produce allbctl_windows_amd64.exe
  # Boot:  vagrant up windows10
  # Test:  vagrant powershell windows10 -c "C:\\allbctl-test\\allbctl.exe version"
  # Shell: vagrant powershell windows10
  config.vm.define "windows10" do |win|
    win.vm.box = "gusztavvargadr/windows-10"
    win.vm.hostname = "allbctl-win10-test"
    win.vm.boot_timeout = 600  # Windows is slow to boot; default 300s is not enough

    win.vm.provider "virtualbox" do |vb|
      vb.name = "allbctl-windows10-test"
      vb.gui = false   # headless; set VAGRANT_GUI=1 to enable desktop
      vb.memory = "4096"
      vb.cpus = 2
    end

    # Sync the project root into the VM so the binary is available at C:\vagrant
    win.vm.synced_folder ".", "/vagrant", disabled: false

    # Setup: copy binary + add to machine PATH, create a test git repo
    # for testing `allbctl status projects`
    win.vm.provision "shell", privileged: true,
      path: "scripts/vagrant-windows-setup.ps1"

    # Smoke-test provision: runs allbctl commands and prints results
    win.vm.provision "shell", run: "never", name: "smoke-test", privileged: false,
      path: "scripts/vagrant-windows-smoke-test.ps1"
  end
end
