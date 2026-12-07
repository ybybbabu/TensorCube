package config

import "github.com/fsnotify/fsnotify"

// Watcher 表示一个可关闭的配置文件监听器。
type Watcher interface {
	// Close 停止监听配置文件变化。
	Close()
}

// WatchFile 监听指定 YAML 文件变化，并在重新加载成功后回调最新配置。
func WatchFile(path string, onChange func(Config)) (Watcher, error) {
	v := newViper()
	v.SetConfigFile(path)
	if _, err := readConfig(v); err != nil {
		return nil, err
	}
	watcher, err := fsnotify.NewWatcher()
	if err != nil {
		return nil, err
	}
	if err := watcher.Add(path); err != nil {
		_ = watcher.Close()
		return nil, err
	}
	fw := &fileWatcher{watcher: watcher}
	go fw.run(path, onChange)
	return fw, nil
}

type fileWatcher struct {
	watcher *fsnotify.Watcher
}

func (w *fileWatcher) Close() {
	_ = w.watcher.Close()
}

func (w *fileWatcher) run(path string, onChange func(Config)) {
	for {
		select {
		case event, ok := <-w.watcher.Events:
			if !ok {
				return
			}
			if event.Op&(fsnotify.Write|fsnotify.Create) == 0 {
				continue
			}
			next := newViper()
			next.SetConfigFile(path)
			cfg, err := readConfig(next)
			if err == nil {
				onChange(cfg)
			}
		case _, ok := <-w.watcher.Errors:
			if !ok {
				return
			}
		}
	}
}
