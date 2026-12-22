package bot
import (
 "context"
 "fmt"
 "go.mau.fi/whatsmeow"
)
func (s *Service) checkGlobalMediaSize(size uint64) error {
 limit := s.globalSettings.Snapshot().FeatureFlags.MaxMediaMB
 if limit > 0 && size > uint64(limit)*1024*1024 {
  return fmt.Errorf("ukuran media melebihi batas global %d MB",limit)
 }
 return nil
}
func (s *Service) uploadMedia(ctx context.Context, data []byte, kind whatsmeow.MediaType) (whatsmeow.UploadResponse,error) {
 if err:=s.checkGlobalMediaSize(uint64(len(data))); err!=nil { return whatsmeow.UploadResponse{},err }
 return s.client.Upload(ctx,data,kind)
}
func (s *Service) downloadMedia(ctx context.Context, msg whatsmeow.DownloadableMessage) ([]byte,error) {
 if sized,ok:=msg.(interface{ GetFileLength() uint64 }); ok {
  if err:=s.checkGlobalMediaSize(sized.GetFileLength()); err!=nil { return nil,err }
 }
 data,err:=s.client.Download(ctx,msg)
 if err!=nil { return nil,err }
 if err=s.checkGlobalMediaSize(uint64(len(data))); err!=nil { return nil,err }
 return data,nil
}
