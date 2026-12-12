import sys; sys.path.insert(0,'.')
from lib import *
import cv2
from PIL import Image
# cloud boxes (x0,y0,x1,y1) in native px, generous; found by eye + checked below
boxes={
 '941c169c':(1060,150,1700,560),
 '7bc5a983':(1060,60,1700,480),
 'e5182fea':(1080,20,1700,420),
 '38cf75b9':(1080,40,1700,460),
 'b567d3e7':(1080,40,1700,460),
}
for k,(x0,y0,x1,y1) in boxes.items():
    rgb=np.asarray(Image.open(A+k+'-image.png').convert('RGB'))
    L=luma(rgb.astype(np.int32))
    bg=ndi.median_filter(L,size=25)
    dark=(bg-L)>=12
    bright=(L-bg)>=25
    m=dark|bright
    lab,n=ndi.label(m)
    sizes=ndi.sum(m,lab,range(1,n+1))
    small=np.isin(lab,[i+1 for i,s in enumerate(sizes) if s<=400])
    box=np.zeros_like(small); box[y0:y1,x0:x1]=True
    mask=ndi.binary_dilation(small&box,iterations=3)
    # keep HUD (health bar ~ y 150-175 at x 990-1570) untouched
    mask[140:185,980:1580]=False
    out=cv2.inpaint(np.ascontiguousarray(rgb[...,::-1]),mask.astype(np.uint8)*255,5,cv2.INPAINT_TELEA)[...,::-1]
    Image.fromarray(out).save('gen/'+k+'-before.png')
    Image.fromarray((mask*255).astype(np.uint8)).save('gen/'+k+'-mask.png')
    print(k,'masked px',mask.sum())
