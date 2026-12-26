package log

import (
	"sync"

	"github.com/xtls/xray-core/common/errors"
	"github.com/xtls/xray-core/common/log"
)

type HandlerCreatorOptions struct {
	Path string
}

type HandlerCreator func(LogType, HandlerCreatorOptions) (log.Handler, error)

// HandlerCreators maps log types to their log.Handler constructors.
var HandlerCreators = map[LogType]HandlerCreator{
	LogType_Console: func(lt LogType, options HandlerCreatorOptions) (log.Handler, error) {
		return log.NewLogger(log.CreateStdoutLogWriter()), nil
	},
	LogType_File: func(lt LogType, options HandlerCreatorOptions) (log.Handler, error) {
		creator, err := log.CreateFileLogWriter(options.Path)
		if err != nil {
			return nil, err
		}
		return log.NewLogger(creator), nil
	},
	LogType_None: func(lt LogType, options HandlerCreatorOptions) (log.Handler, error) {
		return nil, nil
	},
}

var creatorMu sync.RWMutex

// RegisterHandlerCreator preserves the embedding API for Android clients.
func RegisterHandlerCreator(kind LogType, creator HandlerCreator) error {
	if creator == nil {
		return errors.New("nil HandlerCreator")
	}
	creatorMu.Lock()
	defer creatorMu.Unlock()
	HandlerCreators[kind] = creator
	return nil
}
func createHandler(logType LogType, options HandlerCreatorOptions) (log.Handler, error) {
	creatorMu.RLock()
	creator, found := HandlerCreators[logType]
	creatorMu.RUnlock()
	if !found {
		return nil, errors.New("unable to create log handler for ", logType)
	}
	return creator(logType, options)
}
