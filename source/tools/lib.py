import numpy as np
from PIL import Image
from scipy import ndimage as ndi
A='/mnt/user-data/attachments/5644d16e-5347-5e1c-a165-cd7e247a2aa7/'
def load(n):
    return np.asarray(Image.open(A+n).convert('RGB')).astype(np.int32)
def luma(rgb):
    return (rgb[...,0]*77+rgb[...,1]*150+rgb[...,2]*29)>>8
def half(l):
    h,w=l.shape; h&=~1; w&=~1; l=l[:h,:w]
    return np.minimum(np.minimum(l[0::2,0::2],l[0::2,1::2]),np.minimum(l[1::2,0::2],l[1::2,1::2]))
def closing(l,size=7):
    d=ndi.grey_dilation(l,size=(size,size),mode='nearest')
    return ndi.grey_erosion(d,size=(size,size),mode='nearest')
def cand(rgb,size=7,con=50,br=133):
    l=half(luma(rgb)); c=closing(l,size)
    return l,c,(c>=br)&(c-l>=con)
